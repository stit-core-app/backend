package mapfile_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/mapfile"
)

// Новая карта — паспорт со статусом draft, первая дорожка-актор и пустые узлы в виде писателя: ключи паспорта — по
// схеме, пустого поля нет, кавычки и переносы в значениях — как есть.
func TestNew(t *testing.T) {
	t.Parallel()
	codec := mapfile.New()

	full, err := codec.New(xpm.NewMapInput{
		Name: "Запись \"к врачу\"", Modality: "как будет", Actor: "Пациент", Purpose: "Найти потери", Start: "Звонок",
		End: "Приём", Context: "Сеть клиник:\nдва филиала", Pair: "zapis-k-vrachu",
	}, "patsient")

	require.NoError(t, err)
	tree, err := codec.Tree(full)
	require.NoError(t, err)
	require.Equal(t, map[string]any{
		"name": "Запись \"к врачу\"", "purpose": "Найти потери", "modality": "как будет", "pair": "zapis-k-vrachu",
		"boundary": map[string]any{"start": "Звонок", "end": "Приём"}, "status": "draft", "context": "Сеть клиник:\nдва филиала",
	}, tree["map"])
	require.Equal(t, []any{map[string]any{"id": "patsient", "name": "Пациент", "kind": "актор"}}, tree["lanes"])
	require.Equal(t, []any{}, tree["nodes"])
	again, err := codec.Format(full)
	require.NoError(t, err)
	require.Equal(t, string(full), string(again), "the new map is in the writer's form")

	bare, err := codec.New(xpm.NewMapInput{Name: "Отгрузка", Modality: "как есть", Actor: "Потребитель", End: "Склад"}, "potrebitel")
	require.NoError(t, err)
	tree, err = codec.Tree(bare)
	require.NoError(t, err)
	require.Equal(t, map[string]any{
		"name": "Отгрузка", "modality": "как есть", "status": "draft", "boundary": map[string]any{"end": "Склад"},
	}, tree["map"])
	plain, err := codec.New(xpm.NewMapInput{Name: "Отгрузка", Modality: "как есть", Actor: "Потребитель"}, "potrebitel")
	require.NoError(t, err)
	tree, err = codec.Tree(plain)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"name": "Отгрузка", "modality": "как есть", "status": "draft"}, tree["map"])
}
