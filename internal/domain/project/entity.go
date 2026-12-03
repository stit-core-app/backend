package project

import (
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// State — состояние проекта на этом устройстве: архивный проект только читают.
type State string

const (
	StateActive   State = "active"
	StateArchived State = "archived"
)

// Origin — откуда проект: подключён по пути к форку или принесён приложением.
type Origin string

const (
	OriginConnected Origin = "connected"
	OriginBuiltin   Origin = "builtin"
)

// Project — стратегия заказчика на этом устройстве: форк в папке проектов. Org — организация форка, ключ проекта на
// любом устройстве; Strategy — путь к форку без ссылок; Description — описание от агента при подключении, пусто — его
// нет.
type Project struct {
	ID          string
	Org         string
	Name        string
	Strategy    string
	Description string
	State       State
	Origin      Origin
	Version     int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// orgPattern — организация форка: kebab-case латиницей, как организация в Gitea и на GitHub.
var orgPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// NewProject — подключённый проект до сохранения: ID, версию и время проставляет репозиторий. Путь — абсолютный и
// чистый: без «..», «.» и лишних разделителей. NUL Postgres в TEXT не примет.
func NewProject(org, name, strategy string) (*Project, error) {
	if len(org) > maxOrgLen || !orgPattern.MatchString(org) {
		return nil, ErrInvalidOrg
	}
	if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > maxNameLen || strings.ContainsRune(name, 0) {
		return nil, ErrInvalidName
	}
	if !filepath.IsAbs(strategy) || filepath.Clean(strategy) != strategy || len(strategy) > maxStrategyLen ||
		strings.ContainsRune(strategy, 0) {
		return nil, ErrInvalidStrategy
	}
	return &Project{Org: org, Name: name, Strategy: strategy, State: StateActive, Origin: OriginConnected}, nil
}

// NewBuiltinProject — встроенный проект до сохранения: поля — по правилам подключённого, путь — его папка в папке
// данных приложения.
func NewBuiltinProject(org, name, strategy string) (*Project, error) {
	p, err := NewProject(org, name, strategy)
	if err != nil {
		return nil, err
	}
	p.Origin = OriginBuiltin
	return p, nil
}

// Describe — описание проекта от агента: пробелы по краям срезаются, пустое — описания нет; длиннее maxDescriptionLen
// знаков или с NUL — ErrInvalidDescription.
func (p *Project) Describe(text string) error {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > maxDescriptionLen || strings.ContainsRune(text, 0) {
		return ErrInvalidDescription
	}
	p.Description = text
	return nil
}

// Root — корень форка, по которому его читает приложение: в локальной установке папка проектов смонтирована по тому же
// пути, что у человека. У встроенного проекта пусто: его папка — в данных приложения, у человека она по другому пути.
func (p *Project) Root() string {
	if p.Origin == OriginBuiltin {
		return ""
	}
	return p.Strategy
}

// Archive — проект в архив на этом устройстве: его карты только читают. Встроенный проект в архив не уходит —
// ErrBuiltInArchive.
func (p *Project) Archive() error {
	if p.Origin == OriginBuiltin {
		return ErrBuiltInArchive
	}
	p.State = StateArchived
	return nil
}

// Unarchive — проект снова в работе.
func (p *Project) Unarchive() { p.State = StateActive }

// CanWrite — в карты проекта пишут: проект в работе.
func (p *Project) CanWrite() bool { return p.State == StateActive }
