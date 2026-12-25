/*
 * @Author: LinkLeong link@icewhale.org
 * @Date: 2022-07-26 18:13:22
 * @LastEditors: LinkLeong
 * @LastEditTime: 2022-08-04 20:10:31
 * @FilePath: /CasaOS/service/connections.go
 * @Description:
 * @Website: https://www.casaos.io
 * Copyright (c) 2022 by icewhale, All Rights Reserved.
 */
package service

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/IceWhaleTech/CasaOS-Common/utils/logger"
	"github.com/IceWhaleTech/CasaOS/service/model"
	model2 "github.com/IceWhaleTech/CasaOS/service/model"
	"github.com/moby/sys/mount"
	"github.com/moby/sys/mountinfo"
	"go.uber.org/zap"
	"golang.org/x/sys/unix"
	"gorm.io/gorm"
)

type ConnectionsService interface {
	GetConnectionsList() (connections []model2.ConnectionsDBModel)
	GetConnectionByHost(host string) (connections []model2.ConnectionsDBModel)
	GetConnectionByID(id string) (connections model2.ConnectionsDBModel)
	CreateConnection(connection *model2.ConnectionsDBModel)
	DeleteConnection(id string)
	UpdateConnection(connection *model2.ConnectionsDBModel)
	MountSmaba(username, host, directory, port, mountPoint, password string) error
	UnmountSmaba(mountPoint string) error
}

type connectionsStruct struct {
	db *gorm.DB
}

func (s *connectionsStruct) GetConnectionByHost(host string) (connections []model2.ConnectionsDBModel) {
	s.db.Select("username,host,status,id").Where("host = ?", host).Find(&connections)
	return
}

func (s *connectionsStruct) GetConnectionByID(id string) (connections model2.ConnectionsDBModel) {
	s.db.Select("username,password,host,status,id,directories,mount_point,port").Where("id = ?", id).First(&connections)
	return
}

func (s *connectionsStruct) GetConnectionsList() (connections []model2.ConnectionsDBModel) {
	s.db.Select("username,host,port,status,id,mount_point").Find(&connections)
	return
}

func (s *connectionsStruct) CreateConnection(connection *model2.ConnectionsDBModel) {
	s.db.Create(connection)
}

func (s *connectionsStruct) UpdateConnection(connection *model2.ConnectionsDBModel) {
	s.db.Save(connection)
}

func (s *connectionsStruct) DeleteConnection(id string) {
	s.db.Where("id= ?", id).Delete(&model.ConnectionsDBModel{})
}

func (s *connectionsStruct) MountSmaba(username, host, directory, port, mountPoint, password string) error {
	ip, err := net.ResolveIPAddr("ip", host)
	if err != nil {
		return err
	}
	source := fmt.Sprintf("//%s/%s", host, directory)
	options := cifsOptions(username, password, ip.String(), port)
	const flags = unix.MS_NOATIME | unix.MS_NODEV | unix.MS_NOSUID

	// Without a character set, some systems show names with accents or in other
	// scripts as garbage. Not every kernel includes utf8.
	if err := unix.Mount(source, mountPoint, "cifs", flags, options+",iocharset=utf8"); err == nil {
		return nil
	}
	return unix.Mount(source, mountPoint, "cifs", flags, options)
}

// cifsOptions returns the options that the kernel needs to mount a share. The
// kernel does not look up host names, so it needs the address.
func cifsOptions(username, password, ip, port string) string {
	// By default only root can write, and most apps run as another user. The
	// server still limits what the connected account may change.
	options := []string{"ip=" + ip, "username=" + username, "file_mode=0777", "dir_mode=0777"}
	if port != "" {
		options = append(options, "port="+port)
	}
	// In a password, two commas stand for one comma.
	options = append(options, "password="+strings.ReplaceAll(password, ",", ",,"))
	return strings.Join(options, ",")
}

func (s *connectionsStruct) UnmountSmaba(mountPoint string) error {
	return mount.Unmount(mountPoint)
}

// ReleaseMountPoints unmounts what is mounted directly below base and removes the
// folders that are left empty. It never deletes files: a share can still be
// mounted there, for example when it was mounted twice, and deleting its folder
// would delete the files on the remote server.
func ReleaseMountPoints(base string, unmount func(mountPoint string) error) error {
	entries, err := os.ReadDir(base)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(base, entry.Name())
		if err := unmountAll(path, unmount); err != nil {
			errs = append(errs, fmt.Errorf("unmount %s: %w", path, err))
			continue
		}
		_ = os.Remove(path) // fails if there are files in it
	}
	_ = os.Remove(base)
	return errors.Join(errs...)
}

// unmountAll also unmounts what is mounted below the topmost mount.
func unmountAll(path string, unmount func(mountPoint string) error) error {
	for {
		if err := unmount(path); err != nil {
			return err
		}
		if mounted, err := mountinfo.Mounted(path); err != nil || !mounted {
			return err
		}
	}
}

// MountShares mounts shares below baseHostPath, unless they are mounted already.
// It leaves no folder behind for a share it cannot mount, because an empty
// folder looks like an empty share. Failures are usual, since a server also lists
// shares that the user cannot open, so they are only an error if nothing works.
func MountShares(baseHostPath string, shares []string, mountShare func(share, mountPoint string) error) error {
	mounted := 0
	var errs []error
	for _, share := range shares {
		if strings.HasSuffix(share, "$") {
			continue // administrative
		}
		mountPoint := filepath.Join(baseHostPath, share)
		if isMounted, _ := mountinfo.Mounted(mountPoint); isMounted {
			mounted++
			continue
		}
		if err := os.MkdirAll(mountPoint, 0o755); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := mountShare(share, mountPoint); err != nil {
			errs = append(errs, fmt.Errorf("mount %s: %w", mountPoint, err))
			_ = os.Remove(mountPoint)
			continue
		}
		mounted++
	}
	err := errors.Join(errs...)
	if err != nil {
		logger.Error("some network shares were not mounted", zap.Error(err))
	}
	if mounted > 0 {
		return nil
	}
	_ = os.Remove(baseHostPath)
	return err
}

func NewConnectionsService(db *gorm.DB) ConnectionsService {
	return &connectionsStruct{db: db}
}
