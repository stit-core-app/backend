package exchange

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"

	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/idkit"
)

// actionAdd — действие первой правки журнала новой карты: карта целиком добавлением.
const actionAdd = "add"

// CreateMap — новая карта проекта по окну «Добавить карту»: адрес — из названия транслитом, мимо карт проекта в базе и в
// файлах форка; паспорт, первая дорожка и пустые узлы ложатся в журнал первой правкой add с подписью — в одной
// транзакции с папкой карты и проверкой итога утилитой слоя; после записи в базу файлы карты догоняют её. Ответ —
// карточка новой карты. Повтор ключа запроса с тем же телом отдаёт ту же карту, с другим — ErrRequestReused; правку
// агента кабинет пока не принимает.
func (uc *Usecase) CreateMap(ctx context.Context, in CreateMapInput) (*MapCard, error) {
	caller, ok := identity.From(ctx)
	if !ok {
		return nil, &policy.ForbiddenError{Reason: "no identity"}
	}
	if d := uc.d.Policy.CanEditMap(ctx, caller); !d.IsAllowed {
		return nil, &policy.ForbiddenError{Reason: d.Reason}
	}
	if caller.Agent {
		return nil, ErrAgentEditsDisabled
	}
	if idkit.Validate(in.RequestID) != nil {
		return nil, ErrInvalidRequestID
	}
	hash := createHash(in)
	slug, err := uc.d.Changes.Created(ctx, in.ProjectID, in.RequestID, hash)
	if err != nil {
		return nil, err
	}
	if slug == "" {
		by, err := uc.d.Signatures.Name(ctx, caller.UserID)
		if err != nil {
			return nil, err
		}
		if slug, err = uc.create(ctx, in, by, hash); err != nil {
			return nil, err
		}
		uc.d.Log.Info(ctx, "map created", "project_id", in.ProjectID, "map", slug)
		// Карта записана: обрыв запроса клиентом не останавливает запись её файлов.
		uc.writeFiles(context.WithoutCancel(ctx), in.ProjectID, slug)
	}
	return uc.card(ctx, in.ProjectID, slug)
}

// create — новая карта in в базе: занятые адреса — карты проекта в файлах форка и в базе; папка, журнал с первой
// правкой, проверка итога утилитой слоя и карта — одной транзакцией. Ответ — адрес карты.
func (uc *Usecase) create(ctx context.Context, in CreateMapInput, by, hash string) (string, error) {
	taken, err := uc.d.Strategy.Maps(ctx, in.ProjectID)
	if err != nil {
		return "", err
	}
	folders, err := uc.d.Folders.List(ctx, in.ProjectID)
	if err != nil {
		return "", err
	}
	for _, f := range folders {
		taken = append(taken, f.Slug)
	}
	created, err := uc.d.Editor.NewMap(ctx, in.ProjectID, taken, in)
	if err != nil {
		return "", err
	}
	saveJournal, err := uc.d.Journals.PrepareJournal(ctx, in.ProjectID, created.Slug, nil)
	if err != nil {
		return "", err
	}
	return created.Slug, uc.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		if err := uc.d.Folders.Create(txCtx, in.ProjectID, created.Slug); err != nil {
			return err
		}
		if err := saveJournal(txCtx); err != nil {
			return err
		}
		if _, err := uc.d.Changes.Record(txCtx, RecordInput{
			ProjectID: in.ProjectID, Slug: created.Slug, RequestID: in.RequestID, Hash: hash,
			Drafts: []Draft{{At: stamp(uc.d.Clock.Now()), By: by, Action: actionAdd, Items: created.Items}},
		}); err != nil {
			return err
		}
		if err := uc.check(txCtx, in.ProjectID, created.Slug, created.Source); err != nil {
			return err
		}
		return created.Save(txCtx)
	})
}

// card — карточка карты slug проекта, как в перечне карт.
func (uc *Usecase) card(ctx context.Context, projectID, slug string) (*MapCard, error) {
	folders, err := uc.d.Folders.List(ctx, projectID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(folders, func(f Folder) bool { return f.Slug == slug })
	if i < 0 {
		return nil, ErrMapNotFound
	}
	def, err := uc.d.Builtin.Default(ctx)
	if err != nil {
		return nil, err
	}
	cards, err := uc.cards(ctx, projectID, folders[i:i+1], def)
	if err != nil {
		return nil, err
	}
	return &cards[0], nil
}

// createHash — отпечаток тела запроса новой карты: повтор ключа с другим телом — не повтор.
func createHash(in CreateMapInput) string {
	var b []byte
	for _, f := range []string{"create", in.Name, in.Modality, in.Actor, in.Purpose, in.Start, in.End, in.Context, in.Pair} {
		b = strconv.AppendQuote(b, f)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
