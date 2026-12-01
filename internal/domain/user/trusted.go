package user

import (
	"context"

	"go.uber.org/fx"

	"git.stit.tech/stit-core/golibinfra/authnkit"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

type TrustedDeps struct {
	fx.In

	Repo     Repository
	Hasher   authnkit.Hasher
	Tx       pgkit.Transactor
	Sessions Sessions
}

// Trusted — операции user для других доменов, без policy: решение принял вызывающий, и берут их
// только адаптеры module/ потребителей (archtest).
type Trusted struct {
	d TrustedDeps
}

// TrustedErrors — ошибки каждого метода Trusted, кроме сбоев инфраструктуры: адаптер потребителя переводит ошибки
// методов, которые зовёт; перечень держат тест Trusted и archtest.
var TrustedErrors = map[string][]error{
	"LookupByID":     {ErrNotFound},
	"LockByID":       {ErrNotFound},
	"LookupByEmail":  {ErrNotFound},
	"HashPassword":   {ErrWeakPassword, ErrPasswordTooLong, ErrBusy},
	"UpdatePassword": {ErrNotFound, ErrConcurrentUpdate},
}

func NewTrusted(d TrustedDeps) *Trusted { return &Trusted{d: d} }

func (t *Trusted) LookupByID(ctx context.Context, id string) (*User, error) {
	return t.d.Repo.GetByID(ctx, id)
}

// LockByID — LookupByID под блокировкой строки до конца транзакции из ctx: идущую смену пароля, роли или
// статуса читатель дожидается, а начатая после ждёт его транзакцию.
func (t *Trusted) LockByID(ctx context.Context, id string) (*User, error) {
	return t.d.Repo.GetByIDForShare(ctx, id)
}

func (t *Trusted) LookupByEmail(ctx context.Context, email string) (*User, error) {
	return t.d.Repo.GetByEmail(ctx, emailKey(email))
}

// HashPassword — хэш нового пароля по правилу пароля продукта: правило и хэш у владельца учётной записи, а запись
// (UpdatePassword) — в транзакции вызывающего, без хэширования внутри неё.
func (t *Trusted) HashPassword(ctx context.Context, plain string) (string, error) {
	return hashPassword(ctx, t.d.Hasher, plain)
}

// UpdatePassword меняет пароль и той же транзакцией закрывает все сессии пользователя: сессии старого
// пароля не переживают ни смену, ни сброс.
func (t *Trusted) UpdatePassword(ctx context.Context, userID, hash string, version int) error {
	return t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		if _, err := t.d.Repo.UpdatePassword(txCtx, userID, hash, version); err != nil {
			return err
		}
		return t.d.Sessions.RevokeAll(txCtx, userID)
	})
}
