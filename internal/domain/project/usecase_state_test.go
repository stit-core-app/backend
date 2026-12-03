package project_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/project/mocks"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

// Проект в архив и обратно: состояние ложится в базу с проверкой версии, ответ — карточка перечня; проект уже в этом
// состоянии — та же карточка без записи.
func TestChangeProjectState(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		from     project.State
		archived bool
		want     project.State
		write    bool
	}{
		{"archive", project.StateActive, true, project.StateArchived, true},
		{"unarchive", project.StateArchived, false, project.StateActive, true},
		{"already archived", project.StateArchived, true, project.StateArchived, false},
		{"already active", project.StateActive, false, project.StateActive, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := stored(resolved)
			p.State = tc.from
			repo := mocks.NewMockProjectRepository(t)
			repo.EXPECT().GetByID(mock.Anything, "id-1").Return(p, nil).Once()
			if tc.write {
				repo.EXPECT().Update(mock.Anything, mock.MatchedBy(func(p *project.Project) bool {
					return p.ID == "id-1" && p.State == tc.want
				})).Return(nil).Once()
			}

			got, err := newUC(t, repo, mocks.NewMockStrategyFork(t), one).ChangeProjectState(identitytest.Admin("a1"), "id-1", tc.archived)

			require.NoError(t, err)
			require.Equal(t, tc.want, got.Project.State)
			require.Equal(t, card(p), got)
		})
	}
}

// Встроенный проект в архив не уходит — отказ без записи; проекта нет или запись изменилась параллельно — отказ;
// сводку карт не прочитать — отказ, а не карточка без сводки; не админ и запрос без личности — отказ до хранилища.
func TestChangeProjectState_Refused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	builtin := stored(resolved)
	builtin.Origin = project.OriginBuiltin
	repo := mocks.NewMockProjectRepository(t)
	repo.EXPECT().GetByID(mock.Anything, "id-1").Return(builtin, nil).Once()
	_, err := newUC(t, repo, mocks.NewMockStrategyFork(t), nil).ChangeProjectState(identitytest.Admin("a1"), "id-1", true)
	require.ErrorIs(t, err, project.ErrBuiltInArchive)
	require.Equal(t, project.StateActive, builtin.State)

	repo = mocks.NewMockProjectRepository(t)
	repo.EXPECT().GetByID(mock.Anything, "id-9").Return(nil, project.ErrNotFound).Once()
	_, err = newUC(t, repo, mocks.NewMockStrategyFork(t), nil).ChangeProjectState(identitytest.Admin("a1"), "id-9", true)
	require.ErrorIs(t, err, project.ErrNotFound)

	repo = mocks.NewMockProjectRepository(t)
	repo.EXPECT().GetByID(mock.Anything, "id-1").Return(stored(resolved), nil).Once()
	repo.EXPECT().Update(mock.Anything, mock.Anything).Return(project.ErrConcurrentUpdate).Once()
	_, err = newUC(t, repo, mocks.NewMockStrategyFork(t), nil).ChangeProjectState(identitytest.Admin("a1"), "id-1", true)
	require.ErrorIs(t, err, project.ErrConcurrentUpdate)

	repo, folders := mocks.NewMockProjectRepository(t), mocks.NewMockMapFolderRepository(t)
	repo.EXPECT().GetByID(mock.Anything, "id-1").Return(stored(resolved), nil).Once()
	folders.EXPECT().List(mock.Anything, "id-1").Return(nil, failure).Once()
	got, err := newCardsUC(repo, mocks.NewMockStrategyFork(t), mocks.NewMockBuiltinMaps(t), folders, mocks.NewMockMapJournals(t)).
		ChangeProjectState(identitytest.Admin("a1"), "id-1", false)
	require.ErrorIs(t, err, failure)
	require.Nil(t, got)

	for _, ctx := range []context.Context{identitytest.Client("u1"), identitytest.Anon()} {
		_, err := newUC(t, mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t), nil).ChangeProjectState(ctx, "id-1", true)

		var forbidden *policy.ForbiddenError
		require.ErrorAs(t, err, &forbidden)
	}
}
