package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"cloudpan/internal/dto"
	"cloudpan/internal/fscore"
	"cloudpan/internal/middleware"
)

// BlobAdminHandler 管理端「存储内核 / Blob 管理」：只读总览、对象列表、引用追踪、一致性校验与手动 GC。
// 该能力属于核心存储管理，官方母程序与 GitHub 公开版使用同一套接口与页面；
// 不涉及母程序专属的应用商店托管、下载中心或公开版系统更新端点，不改变任何 edition 门控。
type BlobAdminHandler struct{}

func blobAdminFail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "msg": "对象或策略不存在"})
	case strings.Contains(err.Error(), "仅本地存储策略"), strings.Contains(err.Error(), "非法内容哈希"), strings.Contains(err.Error(), "不支持的 GC 模式"):
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "msg": err.Error()})
	}
}

func (h *BlobAdminHandler) Overview(c *gin.Context) {
	ov, err := fscore.GetBlobOverview()
	if err != nil {
		blobAdminFail(c, err)
		return
	}
	dto.OK(c, ov)
}

func (h *BlobAdminHandler) List(c *gin.Context) {
	policyID, _ := strconv.Atoi(c.Query("policyId"))
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if policyID > 0 {
		if _, err := fscore.ValidateLocalBlobPolicy(uint(policyID)); err != nil {
			blobAdminFail(c, err)
			return
		}
	}
	total, items, err := fscore.ListBlobObjects(uint(policyID), c.Query("state"), c.Query("keyword"), page, size)
	if err != nil {
		blobAdminFail(c, err)
		return
	}
	dto.OK(c, dto.PageOut{Total: total, Items: items})
}

func (h *BlobAdminHandler) Detail(c *gin.Context) {
	policyID, _ := strconv.Atoi(c.Query("policyId"))
	if policyID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": "缺少策略 ID"})
		return
	}
	hash := c.Query("hash")
	if hash == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": "缺少对象哈希"})
		return
	}
	d, err := fscore.GetBlobDetail(uint(policyID), hash)
	if err != nil {
		blobAdminFail(c, err)
		return
	}
	dto.OK(c, d)
}

func (h *BlobAdminHandler) Verify(c *gin.Context) {
	policyID, _ := strconv.Atoi(c.Query("policyId"))
	if policyID < 0 {
		policyID = 0
	}
	rep, err := fscore.VerifyLocalBlobs(uint(policyID))
	if err != nil {
		blobAdminFail(c, err)
		return
	}
	dto.OK(c, rep)
}

func (h *BlobAdminHandler) GC(c *gin.Context) {
	var in struct {
		Mode     string `json:"mode"`
		PolicyID uint   `json:"policyId"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": "请求参数错误"})
		return
	}
	res, err := fscore.RunBlobGC(in.Mode, in.PolicyID)
	if err != nil && res == nil {
		blobAdminFail(c, err)
		return
	}
	label := "到期宽限回收"
	if strings.EqualFold(strings.TrimSpace(in.Mode), "zero") {
		label = "立即清理零引用"
	}
	scope := "全部本地策略"
	if in.PolicyID > 0 {
		scope = fmt.Sprintf("策略 #%d", in.PolicyID)
	}
	msg := fmt.Sprintf("Blob GC（%s，%s）：删除 %d 个对象，释放 %d 字节", label, scope, res.Objects, res.FreedBytes)
	middleware.Audit(c, "admin", msg)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "msg": err.Error(), "data": res})
		return
	}
	dto.OK(c, res)
}
