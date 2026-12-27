package handler

import (
	"github.com/gin-gonic/gin"

	"cloudpan/internal/dto"
	"cloudpan/internal/geo"
)

// WeatherHandler 天气 IP 定位：桌面天气卡「自动(IP)」模式的数据源。
// 定位解析全离线（internal/geo：ip2region xdb + 内嵌坐标表），运行期零外呼、
// 访客 IP 不出本机；天气数据本身仍由浏览器直连 Open-Meteo（CSP 已放行，不变）。
type WeatherHandler struct{}

// Locate GET /api/weather/locate —— 返回调用者自己的定位结果。
// 三态：city（城市+坐标）/ country（国家+主要城市列表）/ unknown（私网/IPv6/库无数据，
// 前端降级为手动选城市）。ip 字段回显调用者自己的公网 IP，仅用于排查定位偏差。
func (h *WeatherHandler) Locate(c *gin.Context) {
	dto.OK(c, geo.Locate(c.ClientIP()))
}
