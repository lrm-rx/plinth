package service

import (
	"errors"

	"gorm.io/gorm"
)

// notFoundOr 当 err 是 gorm.ErrRecordNotFound 时，返回友好的"记录不存在"错误；
// 否则原样返回原始错误——这样真实的数据库故障（超时、断连）不会被误报成"记录不存在"。
func notFoundOr(err error, notFoundMsg string) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return errors.New(notFoundMsg)
	}
	return err
}
