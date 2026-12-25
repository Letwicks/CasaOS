/*
 * @Author: LinkLeong link@icewhale.org
 * @Date: 2022-11-15 15:51:44
 * @LastEditors: LinkLeong
 * @LastEditTime: 2022-11-15 15:55:16
 * @FilePath: /CasaOS/route/init.go
 * @Description:
 * @Website: https://www.casaos.io
 * Copyright (c) 2022 by icewhale, All Rights Reserved.
 */
package route

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	file1 "github.com/IceWhaleTech/CasaOS-Common/utils/file"
	"github.com/IceWhaleTech/CasaOS-Common/utils/logger"
	"github.com/IceWhaleTech/CasaOS/common"
	"github.com/IceWhaleTech/CasaOS/model"
	"github.com/IceWhaleTech/CasaOS/pkg/config"
	"github.com/IceWhaleTech/CasaOS/pkg/samba"
	"github.com/IceWhaleTech/CasaOS/pkg/utils/encryption"
	"github.com/IceWhaleTech/CasaOS/pkg/utils/file"
	v1 "github.com/IceWhaleTech/CasaOS/route/v1"
	"github.com/IceWhaleTech/CasaOS/service"
	"go.uber.org/zap"
)

func InitFunction() {
	go InitNetworkMount()
	go InitInfo()
	//go InitZerotier()
}

func InitInfo() {
	mb := model.BaseInfo{}
	if file.Exists(config.AppInfo.DBPath + "/baseinfo.conf") {
		err := json.Unmarshal(file.ReadFullFile(config.AppInfo.DBPath+"/baseinfo.conf"), &mb)
		if err != nil {
			logger.Error("baseinfo.conf", zap.String("error", err.Error()))
		}
	}
	if file.Exists("/etc/CHANNEL") {
		channel := file.ReadFullFile("/etc/CHANNEL")
		mb.Channel = string(channel)
	}
	mac, err := service.MyService.System().GetMacAddress()
	if err != nil {
		logger.Error("GetMacAddress", zap.String("error", err.Error()))
	}
	mb.Hash = encryption.GetMD5ByStr(mac)
	mb.Version = common.VERSION
	osRelease, _ := file1.ReadOSRelease()

	mb.DriveModel = osRelease["MODEL"]
	if len(mb.DriveModel) == 0 {
		mb.DriveModel = "Casa"
	}
	os.Remove(config.AppInfo.DBPath + "/baseinfo.conf")
	by, err := json.Marshal(mb)
	if err != nil {
		logger.Error("init info err", zap.Any("err", err))
		return
	}
	file.WriteToFullPath(by, config.AppInfo.DBPath+"/baseinfo.conf", 0o666)
}

func InitNetworkMount() {
	time.Sleep(time.Second * 10)
	pending := map[uint]bool{}
	for _, connection := range service.MyService.Connections().GetConnectionsList() {
		pending[connection.ID] = true
	}
	mountConnections(pending)

	err := service.MyService.Storage().CheckAndMountAll()
	if err != nil {
		logger.Error("mount storage err", zap.Any("err", err))
	}

	// After a power cut, a server can take longer to start than CasaOS.
	for wait := time.Minute; len(pending) > 0; wait = min(wait*2, 30*time.Minute) {
		time.Sleep(wait)
		mountConnections(pending)
	}
}

// mountConnections mounts the shares of the pending connections and removes from
// pending the ones that are done or were deleted.
func mountConnections(pending map[uint]bool) {
	listed := map[uint]bool{}
	for _, v := range service.MyService.Connections().GetConnectionsList() {
		listed[v.ID] = true
		if !pending[v.ID] {
			continue
		}
		connection := service.MyService.Connections().GetConnectionByID(fmt.Sprint(v.ID))
		directories, err := samba.GetSambaSharesList(connection.Host, connection.Port, connection.Username, connection.Password)
		if err != nil {
			// The server may only be starting or offline: keep the connection.
			logger.Error("failed to list network shares", zap.Error(err), zap.String("host", connection.Host))
			continue
		}
		baseHostPath := "/mnt/" + connection.Host

		if err := service.ReleaseMountPoints(baseHostPath, service.MyService.Connections().UnmountSmaba); err != nil {
			logger.Error("failed to release network mount points", zap.Error(err), zap.String("path", baseHostPath))
		}
		err = service.MountShares(baseHostPath, directories, func(share, mountPoint string) error {
			return service.MyService.Connections().MountSmaba(connection.Username, connection.Host, share, connection.Port, mountPoint, connection.Password)
		})
		if err != nil {
			continue // logged by MountShares
		}
		connection.Directories = strings.Join(directories, ",")
		service.MyService.Connections().UpdateConnection(&connection)
		delete(pending, v.ID)
	}
	for id := range pending {
		if !listed[id] {
			delete(pending, id)
		}
	}
}
func InitZerotier() {
	v1.CheckNetwork()
}
