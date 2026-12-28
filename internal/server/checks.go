package server

import (
	"errors"

	"gorm.io/gorm"

	"smartiot/internal/model"
	"smartiot/internal/secret"
)

// CheckSecret refuses to start on a database whose stored passwords were encrypted with another key. That happens after a restore on a new
// computer without secret.key. The platform would seem to work, but no stored password could be read,
// and those saved from then on would be unreadable for the others.
func CheckSecret(g *gorm.DB) error {
	const key, word = "secret_check", "smartiot"
	var err error
	for range 2 {
		var x model.Setting // tenant 0 is nobody's, so the settings pages do not show it
		if err = g.Where("tenant_id = 0 AND key_ = ?", key).Limit(1).Find(&x).Error; err != nil {
			return err
		}
		if x.ID != 0 {
			if v, err := secret.Dec(string(x.Value)); err != nil || v != word {
				return errors.New("数据库里的密码是用另一个密钥加密的。请把原来数据目录里的 secret.key 复制过来，或在配置里填和原来一样的 secret")
			}
			return nil
		}
		x = model.Setting{Key: key, Value: model.Text(secret.Enc(word))}
		if err = g.Create(&x).Error; err == nil {
			return nil
		} // another node was faster: look at what it wrote
	}
	return err
}
