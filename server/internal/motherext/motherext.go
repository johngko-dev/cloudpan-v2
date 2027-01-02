// Package motherext 是母程序专属能力的注入点。
//
// 开源构建（GitHub 公开版）中本包只有空钩子：Register/Migrate/Start 均为 nil，
// 母程序专属功能（插件授权签发、虎皮椒收款、商店商品管理等）完全不存在于二进制中。
// 母程序构建（build.sh --mother，-tags mother）会把 private/mother/ 下的专属代码
// 以独立包注入编译，其 init() 在启动时把真实实现赋给这里的全局钩子。
//
// 依赖类型用 any 承载（*config.Config / *handler.SiteHandler），由注入方自行断言，
// 避免 motherext ↔ handler 循环依赖。
package motherext

import "github.com/gin-gonic/gin"

// Deps 母程序专属扩展注册时拿到的核心依赖。
type Deps struct {
	Engine  *gin.Engine
	Config  any // *config.Config
	Site    any // *handler.SiteHandler
	DataDir string
}

var (
	// Register 注册母程序专属路由与服务（Setup 末尾调用一次）。
	Register func(d *Deps)
	// Migrate 创建母程序专属数据表（数据库初始化后调用一次，须幂等）。
	Migrate func()
	// Start 启动母程序专属后台任务（路由装配后调用一次）。
	Start func()
)
