package project_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
)

func TestNewProject(t *testing.T) {
	t.Parallel()
	const org, name, strategy = "acme", "Акме", "/projects/acme/strategy"
	tests := []struct {
		name            string
		org, cust, path string
		wantErr         error
	}{
		{"plain", org, name, strategy, nil},
		{"org with digits and dashes", "acme-2-lab", name, strategy, nil},
		{"org at the limit", strings.Repeat("a", 64), name, strategy, nil},
		{"name at the limit", org, strings.Repeat("я", 200), strategy, nil},
		{"path at the limit", org, name, "/" + strings.Repeat("a", 1023), nil},
		{"org over the limit", strings.Repeat("a", 65), name, strategy, project.ErrInvalidOrg},
		{"empty org", "", name, strategy, project.ErrInvalidOrg},
		{"org in capitals", "Acme", name, strategy, project.ErrInvalidOrg},
		{"org with a trailing dash", "acme-", name, strategy, project.ErrInvalidOrg},
		{"org with an underscore", "acme_lab", name, strategy, project.ErrInvalidOrg},
		{"empty name", org, "", strategy, project.ErrInvalidName},
		{"blank name", org, "  ", strategy, project.ErrInvalidName},
		{"name over the limit", org, strings.Repeat("я", 201), strategy, project.ErrInvalidName},
		{"NUL in the name", org, "a\x00b", strategy, project.ErrInvalidName},
		{"relative path", org, name, "projects/acme", project.ErrInvalidStrategy},
		{"empty path", org, name, "", project.ErrInvalidStrategy},
		{"path with ..", org, name, "/projects/../etc", project.ErrInvalidStrategy},
		{"path with a trailing slash", org, name, "/projects/acme/", project.ErrInvalidStrategy},
		{"path with a double slash", org, name, "/projects//acme", project.ErrInvalidStrategy},
		{"path with .", org, name, "/projects/./acme", project.ErrInvalidStrategy},
		{"path over the limit", org, name, "/" + strings.Repeat("a", 1024), project.ErrInvalidStrategy},
		{"NUL in the path", org, name, "/projects/a\x00b", project.ErrInvalidStrategy},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := project.NewProject(tc.org, tc.cust, tc.path)
			require.ErrorIs(t, err, tc.wantErr)
			if tc.wantErr == nil {
				require.Equal(t, &project.Project{
					Org: tc.org, Name: tc.cust, Strategy: tc.path, State: project.StateActive, Origin: project.OriginConnected,
				}, got)
			}
		})
	}
}

// Встроенный проект — по правилам полей подключённого, происхождение — образ приложения.
func TestNewBuiltinProject(t *testing.T) {
	t.Parallel()
	p, err := project.NewBuiltinProject("stit-core", "Учебный проект", "/data/projects/stit-core")
	require.NoError(t, err)
	require.Equal(t, &project.Project{
		Org: "stit-core", Name: "Учебный проект", Strategy: "/data/projects/stit-core", State: project.StateActive,
		Origin: project.OriginBuiltin,
	}, p)

	_, err = project.NewBuiltinProject("Stit", "Учебный проект", "/data/projects/stit-core")
	require.ErrorIs(t, err, project.ErrInvalidOrg)
}

// Корень форка у человека — путь подключённого проекта; у встроенного его нет: папка — в данных приложения.
func TestProject_Root(t *testing.T) {
	t.Parallel()
	connected, err := project.NewProject("acme", "Акме", "/projects/acme")
	require.NoError(t, err)
	require.Equal(t, "/projects/acme", connected.Root())
	builtin, err := project.NewBuiltinProject("stit-core", "Учебный проект", "/data/projects/stit-core")
	require.NoError(t, err)
	require.Empty(t, builtin.Root())
}

// Описание проекта: пробелы по краям срезаются, пустое — описания нет; на пределе 160 знаков — да, сверх и с NUL — отказ,
// прежнее описание остаётся.
func TestProject_Describe(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, text, want string
		err              error
	}{
		{"trimmed", "  Запись пациентов\n", "Запись пациентов", nil},
		{"empty", " \t", "", nil},
		{"at the limit", strings.Repeat("я", 160), strings.Repeat("я", 160), nil},
		{"over the limit", strings.Repeat("я", 161), "прежнее", project.ErrInvalidDescription},
		{"NUL", "a\x00b", "прежнее", project.ErrInvalidDescription},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &project.Project{Description: "прежнее"}

			err := p.Describe(tc.text)

			require.ErrorIs(t, err, tc.err)
			require.Equal(t, tc.want, p.Description)
		})
	}
}

// Подключённый проект уходит в архив и возвращается в работу; пишут только в карты проекта в работе. Встроенный в архив
// не уходит: отказ, состояние то же.
func TestProject_Archive(t *testing.T) {
	t.Parallel()
	p, err := project.NewProject("acme", "Акме", "/projects/acme/strategy")
	require.NoError(t, err)
	require.True(t, p.CanWrite())

	require.NoError(t, p.Archive())
	require.Equal(t, project.StateArchived, p.State)
	require.False(t, p.CanWrite())
	p.Unarchive()
	require.Equal(t, project.StateActive, p.State)
	require.True(t, p.CanWrite())

	builtin, err := project.NewBuiltinProject("stit-core", "stit-core", "/data/builtin/stit-core")
	require.NoError(t, err)
	require.ErrorIs(t, builtin.Archive(), project.ErrBuiltInArchive)
	require.Equal(t, project.StateActive, builtin.State)
}
