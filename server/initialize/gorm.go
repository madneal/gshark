package initialize

import (
	"errors"

	gormadapter "github.com/casbin/gorm-adapter/v3"
	"github.com/madneal/gshark/global"
	"github.com/madneal/gshark/model"
	"go.uber.org/zap"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func Gorm() *gorm.DB {
	switch global.GVA_CONFIG.System.DbType {
	case "mysql":
		return GormMysql()
	default:
		return GormMysql()
	}
}

func MysqlTables(db *gorm.DB) error {
	if db == nil {
		return errors.New("database connection is required")
	}

	err := db.AutoMigrate(
		model.SysUser{},
		model.SysAuthority{},
		model.SysApi{},
		model.SysBaseMenu{},
		model.SysBaseMenuParameter{},
		model.JwtBlacklist{},
		model.SysOperationRecord{},
		model.Rule{},
		model.Token{},
		model.SearchResult{},
		model.Subdomain{},
		model.Filter{},
		model.Repo{},
		model.Task{},
		model.ScanLog{},
	)
	if err != nil {
		global.GVA_LOG.Error("register table failed", zap.Any("err", err))
		return err
	}
	if err := ensureExtraAPIPermissions(db); err != nil {
		global.GVA_LOG.Warn("ensure extra API permissions failed", zap.Error(err))
	}
	global.GVA_LOG.Info("register table success")
	return nil
}

func ensureExtraAPIPermissions(db *gorm.DB) error {
	var existing int64
	if err := db.Model(&model.SysApi{}).Count(&existing).Error; err != nil || existing == 0 {
		return err
	}
	extraAPIs := []model.SysApi{
		{Path: "/searchResult/ignoreRepo", Description: "忽略整个仓库", ApiGroup: "searchResult", Method: "POST"},
		{Path: "/searchResult/draftReport", Description: "生成众测报告草稿", ApiGroup: "searchResult", Method: "POST"},
		{Path: "/searchResult/hackerOneScopes", Description: "获取 HackerOne 项目资产", ApiGroup: "searchResult", Method: "GET"},
		{Path: "/searchResult/submitHackerOneReport", Description: "提交报告到 HackerOne", ApiGroup: "searchResult", Method: "POST"},
		{Path: "/rule/searchHackerOne", Description: "查询 HackerOne 项目", ApiGroup: "rule", Method: "GET"},
		{Path: "/rule/importHackerOne", Description: "导入 HackerOne 规则", ApiGroup: "rule", Method: "POST"},
	}
	for _, apiItem := range extraAPIs {
		var apiCount int64
		if err := db.Model(&model.SysApi{}).Where("path = ? AND method = ?", apiItem.Path, apiItem.Method).Count(&apiCount).Error; err == nil && apiCount == 0 {
			_ = db.Create(&apiItem).Error
		}
		var casbinCount int64
		if err := db.Model(&gormadapter.CasbinRule{}).
			Where("p_type = ? AND v0 = ? AND v1 = ? AND v2 = ?", "p", "888", apiItem.Path, apiItem.Method).
			Count(&casbinCount).Error; err == nil && casbinCount == 0 {
			_ = db.Create(&gormadapter.CasbinRule{
				PType: "p",
				V0:    "888",
				V1:    apiItem.Path,
				V2:    apiItem.Method,
			}).Error
		}
	}
	return nil
}

func GormMysql() *gorm.DB {
	m := global.GVA_CONFIG.Mysql
	if m.Dbname == "" {
		return nil
	}
	dsn := m.Username + ":" + m.Password + "@tcp(" + m.Path + ")/" + m.Dbname + "?" + m.Config
	mysqlConfig := mysql.Config{
		DSN:                       dsn,   // DSN data source name
		DefaultStringSize:         191,   // string 类型字段的默认长度
		DisableDatetimePrecision:  true,  // 禁用 datetime 精度，MySQL 5.6 之前的数据库不支持
		DontSupportRenameIndex:    true,  // 重命名索引时采用删除并新建的方式，MySQL 5.7 之前的数据库和 MariaDB 不支持重命名索引
		DontSupportRenameColumn:   true,  // 用 `change` 重命名列，MySQL 8 之前的数据库和 MariaDB 不支持重命名列
		SkipInitializeWithVersion: false, // 根据版本自动配置
	}
	if db, err := gorm.Open(mysql.New(mysqlConfig), gormConfig(m.LogMode)); err != nil {
		global.GVA_LOG.Error("mysql connect failed", zap.Error(err))
		return nil
	} else {
		sqlDB, _ := db.DB()
		sqlDB.SetMaxIdleConns(m.MaxIdleConns)
		sqlDB.SetMaxOpenConns(m.MaxOpenConns)
		return db
	}
}

func gormConfig(mod bool) *gorm.Config {
	var config = &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true}
	switch global.GVA_CONFIG.Mysql.LogZap {
	case "silent", "Silent":
		config.Logger = Default.LogMode(logger.Silent)
	case "error", "Error":
		config.Logger = Default.LogMode(logger.Error)
	case "warn", "Warn":
		config.Logger = Default.LogMode(logger.Warn)
	case "info", "Info":
		config.Logger = Default.LogMode(logger.Info)
	case "zap", "Zap":
		config.Logger = Default.LogMode(logger.Info)
	default:
		if mod {
			config.Logger = Default.LogMode(logger.Info)
			break
		}
		config.Logger = Default.LogMode(logger.Silent)
	}
	return config
}
