package store

import (
	"context"

	"gorm.io/gorm"
)

// CredentialRepo 凭据仓储。
type CredentialRepo struct{ db *gorm.DB }

func (r *CredentialRepo) Create(ctx context.Context, c *Credential) error {
	return r.db.WithContext(ctx).Create(c).Error
}

func (r *CredentialRepo) Update(ctx context.Context, c *Credential) error {
	return r.db.WithContext(ctx).Save(c).Error
}

func (r *CredentialRepo) Get(ctx context.Context, id uint64) (*Credential, error) {
	var c Credential
	if err := r.db.WithContext(ctx).First(&c, id).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *CredentialRepo) GetByName(ctx context.Context, name string) (*Credential, error) {
	var c Credential
	if err := r.db.WithContext(ctx).Where("name = ?", name).First(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *CredentialRepo) List(ctx context.Context) ([]Credential, error) {
	var list []Credential
	err := r.db.WithContext(ctx).Order("id asc").Find(&list).Error
	return list, err
}

func (r *CredentialRepo) Delete(ctx context.Context, id uint64) error {
	return r.db.WithContext(ctx).Delete(&Credential{}, id).Error
}
