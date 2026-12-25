/*
 * @Author: LinkLeong link@icewhale.org
 * @Date: 2022-07-26 11:21:14
 * @LastEditors: LinkLeong
 * @LastEditTime: 2022-08-18 11:16:25
 * @FilePath: /CasaOS/service/shares.go
 * @Description:
 * @Website: https://www.casaos.io
 * Copyright (c) 2022 by icewhale, All Rights Reserved.
 */
package service

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/IceWhaleTech/CasaOS-Common/utils/command"
	"github.com/IceWhaleTech/CasaOS-Common/utils/logger"
	"github.com/IceWhaleTech/CasaOS/pkg/config"
	"github.com/IceWhaleTech/CasaOS/pkg/utils/file"
	"github.com/IceWhaleTech/CasaOS/service/model"
	model2 "github.com/IceWhaleTech/CasaOS/service/model"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

type SharesService interface {
	GetSharesList() (shares []model2.SharesDBModel)
	GetSharesByPath(path string) (shares []model2.SharesDBModel)
	GetSharesByName(name string) (shares []model2.SharesDBModel)
	CreateShare(share model2.SharesDBModel)
	DeleteShare(id string)
	UpdateConfigFile()
	InitSambaConfig()
	IsNameReserved(name string) bool
	DeleteShareByPath(path string)
}

type sharesStruct struct {
	db *gorm.DB
}

func (s *sharesStruct) DeleteShareByPath(path string) {
	s.db.Where("path LIKE ?", path+"%").Delete(&model.SharesDBModel{})
	s.UpdateConfigFile()
}

func (s *sharesStruct) GetSharesByName(name string) (shares []model2.SharesDBModel) {
	s.db.Select("anonymous,path,id").Where("name = ?", name).Find(&shares)

	return
}

func (s *sharesStruct) GetSharesByPath(path string) (shares []model2.SharesDBModel) {
	s.db.Select("anonymous,path,id").Where("path = ?", path).Find(&shares)
	return
}

func (s *sharesStruct) GetSharesList() (shares []model2.SharesDBModel) {
	s.db.Select("anonymous,path,id").Find(&shares)
	return
}

func (s *sharesStruct) CreateShare(share model2.SharesDBModel) {
	s.db.Create(&share)
	s.InitSambaConfig()
	s.UpdateConfigFile()
}

func (s *sharesStruct) DeleteShare(id string) {
	s.db.Where("id= ?", id).Delete(&model.SharesDBModel{})
	s.UpdateConfigFile()
}

func (s *sharesStruct) UpdateConfigFile() {
	shares := []model2.SharesDBModel{}
	s.db.Select("anonymous,path").Find(&shares)
	// generated config file
	configStr := ""
	for _, share := range shares {
		dirName := filepath.Base(share.Path)
		configStr += `
[` + dirName + `]
comment = CasaOS share ` + dirName + `
public = Yes
path = ` + share.Path + `
browseable = Yes
read only = No
guest ok = Yes
create mask = 0777
directory mask = 0777
force user = root

`
	}
	// write config file
	file.WriteToPath([]byte(configStr), "/etc/samba", "smb.casa.conf")
	// restart samba
	command.OnlyExec("source " + config.AppInfo.ShellPath + "/helper.sh ;RestartSMBD")
}

// InitSambaConfig makes samba read the shares of CasaOS. A configuration that
// already exists is kept, so the shares it defines go on working.
func (s *sharesStruct) InitSambaConfig() {
	if err := initSambaConfig(sambaConfigPath); err != nil {
		logger.Error("failed to prepare the samba config", zap.Error(err), zap.String("path", sambaConfigPath))
	}
}

func initSambaConfig(path string) error {
	content, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, []byte(defaultSambaConfig), 0o644)
	}
	if err != nil {
		return err
	}
	options := sambaOptions(string(content))
	for _, value := range options["include"] {
		if value == sharesConfigPath {
			return nil
		}
	}

	addition := "\n\n# Added by CasaOS: the folders shared in the Files app.\n[global]\n"
	if len(options["maptoguest"]) == 0 {
		addition += "   map to guest = bad user\n" // without it, open shares ask for a password
	}
	addition += "   include = " + sharesConfigPath + "\n"

	if backup := path + ".bak"; !file.Exists(backup) {
		if err := os.WriteFile(backup, content, 0o600); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(addition)
	return errors.Join(err, f.Close())
}

// sambaOptions returns the values of every option in a samba configuration.
// Samba ignores case and spaces in the names.
func sambaOptions(config string) map[string][]string {
	options := map[string][]string{}
	for _, line := range strings.Split(config, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if name, value, ok := strings.Cut(line, "="); ok {
			name = strings.ToLower(strings.Join(strings.Fields(name), ""))
			options[name] = append(options[name], strings.Trim(strings.TrimSpace(value), `"`))
		}
	}
	return options
}

// IsNameReserved tells whether samba already has a section with this name.
func (s *sharesStruct) IsNameReserved(name string) bool {
	return hasSambaSection(readSambaConfig(sambaConfigPath), name)
}

// readSambaConfig returns the configuration with the files that it includes.
func readSambaConfig(path string) string {
	content, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			logger.Error("failed to read the samba config", zap.Error(err), zap.String("path", path))
		}
		return ""
	}
	resolved, err := exec.Command("testparm", "-s", path).Output()
	if err != nil {
		logger.Error("failed to resolve the samba config", zap.Error(err), zap.String("path", path))
	}
	return string(content) + "\n" + string(resolved)
}

func hasSambaSection(config, name string) bool {
	for _, special := range []string{"global", "homes", "printers"} {
		if strings.EqualFold(name, special) {
			return true
		}
	}
	for _, line := range strings.Split(config, "\n") {
		line = strings.TrimSpace(line)
		if section, _, ok := strings.Cut(strings.TrimPrefix(line, "["), "]"); ok && strings.HasPrefix(line, "[") && strings.EqualFold(strings.TrimSpace(section), name) {
			return true
		}
	}
	return false
}

const (
	sambaConfigPath  = "/etc/samba/smb.conf"
	sharesConfigPath = "/etc/samba/smb.casa.conf"
)

// defaultSambaConfig is only used if samba has no configuration.
const defaultSambaConfig = `# Copyright (c) 2021-2022 CasaOS Inc. All rights reserved.
#
#
#                          ______     _______
#                        (  __  \   (  ___  )
#                        | (  \  )  | (   ) |
#                        | |   ) |  | |   | |
#                        | |   | |  | |   | |
#                        | |   ) |  | |   | |
#                        | (__/  )  | (___) |
#                        (______/   (_______)
#
#                   _          _______   _________
#                  ( (    /|  (  ___  )  \__   __/
#                  |  \  ( |  | (   ) |     ) (
#                  |   \ | |  | |   | |     | |
#                  | (\ \) |  | |   | |     | |
#                  | | \   |  | |   | |     | |
#                  | )  \  |  | (___) |     | |
#                  |/    )_)  (_______)     )_(
#
#   _______    _______    ______    _________   _______
#  (       )  (  ___  )  (  __  \   \__   __/  (  ____ \  |\     /|
#  | () () |  | (   ) |  | (  \  )     ) (     | (    \/  ( \   / )
#  | || || |  | |   | |  | |   ) |     | |     | (__       \ (_) /
#  | |(_)| |  | |   | |  | |   | |     | |     |  __)       \   /
#  | |   | |  | |   | |  | |   ) |     | |     | (           ) (
#  | )   ( |  | (___) |  | (__/  )  ___) (___  | )           | |
#  |/     \|  (_______)  (______/   \_______/  |/            \_/
#
#
# IMPORTANT: CasaOS will not provide technical support for any issues
#            caused by unauthorized modification to the configuration.

[global]
## fruit settings
   min protocol = SMB2
   ea support = yes
## vfs objects = fruit streams_xattr
   fruit:metadata = stream
   fruit:model = Macmini
   fruit:veto_appledouble = no
   fruit:posix_rename = yes
   fruit:zero_file_id = yes
   fruit:wipe_intentionally_left_blank_rfork = yes
   fruit:delete_empty_adfiles = yes
   map to guest = bad user
   include=/etc/samba/smb.casa.conf`

func NewSharesService(db *gorm.DB) SharesService {
	return &sharesStruct{db: db}
}
