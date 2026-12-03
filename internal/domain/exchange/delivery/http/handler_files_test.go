package http_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/exchange/delivery/http/mocks"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/testkit/handlertest"
)

var fileAt = time.Date(2026, 11, 29, 14, 5, 0, 0, time.UTC)

var layerSize int64 = 7

var layerFile = exchange.MapFileInfo{
	Name: "map.yaml", Path: "docs/xpm/clinic/map.yaml", Role: "map", Writer: "app", Exists: true, Size: &layerSize,
	Modified: &fileAt, SHA256: "aa", State: "written",
}

// Дерево файлов карты: корень форка, состояние папки, запись в папку, папки дерева; у файла, которого нет, размер и
// время — null. У встроенного проекта корня нет, у папки без загрузки и записи — их отметок.
func TestListMapFiles_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	loaded := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	uc.EXPECT().ListMapFiles(mock.Anything, "p1", "clinic").Return(&exchange.MapFilesView{
		Slug: "clinic", Name: "Запись к врачу", Root: "/projects/acme",
		Folder: exchange.Folder{
			Slug: "clinic", Sync: "ok", Loaded: &exchange.Stamp{By: "агент", At: loaded}, WrittenAt: &fileAt, FilesWrite: "closed",
		},
		Groups: []exchange.FileGroup{
			{ID: "map", Files: []exchange.MapFileInfo{layerFile, {
				Name: "map.marks.yaml", Path: "docs/xpm/clinic/map.marks.yaml", Role: "marks", Writer: "agent", State: "missing",
			}, {
				Name: "map.findings.yaml", Path: "docs/xpm/clinic/map.findings.yaml", Role: "findings", Writer: "findings", Exists: true,
				State: "unreadable",
			}}},
			{ID: "prep", Files: []exchange.MapFileInfo{}},
		},
	}, nil).Once()
	uc.EXPECT().ListMapFiles(mock.Anything, "p2", "kak-rabotat").Return(&exchange.MapFilesView{
		Slug: "kak-rabotat", Name: "Как работать", Folder: exchange.Folder{Slug: "kak-rabotat", Sync: "behind", FilesWrite: "open"},
		Groups: []exchange.FileGroup{},
	}, nil).Once()
	api := setup(t, uc)

	resp := api.GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/files")
	builtin := api.GetCtx(identitytest.Admin("a1"), "/api/projects/p2/maps/kak-rabotat/files")

	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.JSONEq(t, `{"data":{"map":"clinic","name":"Запись к врачу","root":"/projects/acme","sync":"ok",`+
		`"loaded":{"by":"агент","at":"2026-11-29T12:00:00Z"},"written_at":"2026-11-29T14:05:00Z","files_write":"closed","groups":[`+
		`{"id":"map","files":[{"name":"map.yaml","path":"docs/xpm/clinic/map.yaml","role":"map","writer":"app",`+
		`"exists":true,"size":7,"modified_at":"2026-11-29T14:05:00Z","state":"written"},`+
		`{"name":"map.marks.yaml","path":"docs/xpm/clinic/map.marks.yaml","role":"marks","writer":"agent",`+
		`"exists":false,"size":null,"modified_at":null,"state":"missing"},`+
		`{"name":"map.findings.yaml","path":"docs/xpm/clinic/map.findings.yaml","role":"findings","writer":"findings",`+
		`"exists":true,"size":null,"modified_at":null,"state":"unreadable"}]},{"id":"prep","files":[]}]}}`, resp.Body.String())
	handlertest.AssertStatus(t, builtin, http.StatusOK)
	require.JSONEq(t, `{"data":{"map":"kak-rabotat","name":"Как работать","sync":"behind","files_write":"open","groups":[]}}`,
		builtin.Body.String())
}

// Файл текстом — сведения, как в дереве, sha256 и содержимое.
func TestGetMapFile_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().GetMapFile(mock.Anything, "p1", "clinic", "map.yaml").
		Return(&exchange.MapFileContent{MapFileInfo: layerFile, Text: "xpm: 4\n"}, nil).Once()

	resp := setup(t, uc).GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/files/map.yaml")

	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.JSONEq(t, `{"data":{"name":"map.yaml","path":"docs/xpm/clinic/map.yaml","role":"map","writer":"app",`+
		`"exists":true,"size":7,"modified_at":"2026-11-29T14:05:00Z","state":"written","sha256":"aa","text":"xpm: 4\n"}}`,
		resp.Body.String())
}

// Ошибки файлов карты — коды и статусы таблицы exchange, файл не прочесть текстом — только у файла; имя файла не по
// образцу — отказ схемы до usecase.
func TestMapFiles_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"no project", exchange.ErrNotFound, http.StatusNotFound, "EXCHANGE_PROJECT_NOT_FOUND"},
		{"no map", exchange.ErrMapNotFound, http.StatusNotFound, "EXCHANGE_MAP_NOT_FOUND"},
		{"no fork", exchange.ErrStrategyUnavailable, http.StatusServiceUnavailable, "EXCHANGE_STRATEGY_UNAVAILABLE"},
		{"forbidden", &policy.ForbiddenError{Reason: "admin only"}, http.StatusForbidden, "FORBIDDEN"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc := mocks.NewMockUsecase(t)
			uc.EXPECT().ListMapFiles(mock.Anything, "p1", "clinic").Return(nil, tc.err).Once()
			uc.EXPECT().GetMapFile(mock.Anything, "p1", "clinic", "map.md").Return(nil, tc.err).Once()

			api := setup(t, uc)
			handlertest.AssertAPIError(t, api.GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/files"), tc.status, tc.code)
			handlertest.AssertAPIError(t, api.GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/files/map.md"),
				tc.status, tc.code)
		})
	}
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().GetMapFile(mock.Anything, "p1", "clinic", "map.marks.yaml").Return(nil, exchange.ErrFileNotFound).Once()
	uc.EXPECT().GetMapFile(mock.Anything, "p1", "clinic", "map.findings.yaml").Return(nil, exchange.ErrUnreadableFile).Once()
	api := setup(t, uc)
	handlertest.AssertAPIError(t, api.GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/files/map.marks.yaml"),
		http.StatusNotFound, "EXCHANGE_FILE_NOT_FOUND")
	handlertest.AssertAPIError(t, api.GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/files/map.findings.yaml"),
		http.StatusUnprocessableEntity, "EXCHANGE_UNREADABLE_FILE")
	handlertest.AssertStatus(t, api.GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/files/Map.YAML"),
		http.StatusUnprocessableEntity)
}
