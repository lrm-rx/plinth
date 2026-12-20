package utils

import (
	"strconv"

	"github.com/gin-gonic/gin"
)

// maxPage 限制允许的最大页码，避免客户端传入超大页码引发数据库深翻页。
const maxPage = 10000

// Pagination 是统一的分页结构：Page 为页码（从 1 开始），PageSize 为每页条数，Total 为总记录数。
type Pagination struct {
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}

// GetPagination 从请求查询参数中解析分页信息并做边界收敛：
// page 默认 1，page_size 默认 10；page 收敛到 [1, maxPage]，
// page_size 不在 [1, 100] 范围时回退为默认值 10。
func GetPagination(c *gin.Context) Pagination {
	// 参数缺失或非数字时 Atoi 返回错误，这里忽略错误，直接采用默认值。
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "10"))

	if page < 1 {
		page = 1
	}
	if page > maxPage {
		page = maxPage
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 10
	}

	return Pagination{Page: page, PageSize: pageSize}
}
