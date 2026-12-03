package project

import (
	"cmp"
	"slices"
)

// BuiltinCatalog — опись встроенных проектов из образа приложения по порядку перечня проектов; пусто — встроенных
// проектов на этом устройстве нет.
type BuiltinCatalog struct {
	Projects []BuiltinProject
}

// BuiltinProject — встроенный проект описи: организация, имя, описание для перечня проектов (пусто — его нет), папка
// проекта в папке данных приложения и карты по порядку перечня.
type BuiltinProject struct {
	Org         string
	Name        string
	Description string
	Root        string
	Maps        []BuiltinMap
}

// BuiltinMap — карта описи: адрес, доступ и карта ли это по умолчанию — её кабинет открывает, когда не знает, какую.
type BuiltinMap struct {
	Slug    string
	Access  Access
	Default bool
}

// DefaultMap — карта по умолчанию в базе: встроенный проект и папка карты.
type DefaultMap struct {
	Project *Project
	Folder  *MapFolder
}

// builtinReason — причина «только чтение» у карты описи: текст для агента, кабинет показывает строку реестра.
const builtinReason = "карта-пример приложения: её только читают"

// project — встроенный проект организации org; false — его нет в описи.
func (c BuiltinCatalog) project(org string) (BuiltinProject, bool) {
	i := slices.IndexFunc(c.Projects, func(p BuiltinProject) bool { return p.Org == org })
	if i < 0 {
		return BuiltinProject{}, false
	}
	return c.Projects[i], true
}

// orgs — организации встроенных проектов по порядку описи: в этом порядке они идут первыми в перечне проектов.
func (c BuiltinCatalog) orgs() []string {
	out := make([]string, len(c.Projects))
	for i, p := range c.Projects {
		out[i] = p.Org
	}
	return out
}

// defaultMap — организация и адрес карты по умолчанию; пусто — её в описи нет.
func (c BuiltinCatalog) defaultMap() (string, string) {
	for _, p := range c.Projects {
		if i := slices.IndexFunc(p.Maps, func(m BuiltinMap) bool { return m.Default }); i >= 0 {
			return p.Org, p.Maps[i].Slug
		}
	}
	return "", ""
}

// access — доступ новой папки карты slug встроенного проекта: по описи, карта вне описи правится.
func (p BuiltinProject) access(slug string) (Access, string) {
	i := slices.IndexFunc(p.Maps, func(m BuiltinMap) bool { return m.Slug == slug })
	if i >= 0 && p.Maps[i].Access == AccessReadOnly {
		return AccessReadOnly, builtinReason
	}
	return AccessEditable, ""
}

// order — папки встроенного проекта по порядку описи; папки вне описи — за ними в прежнем порядке.
func (p BuiltinProject) order(folders []*MapFolder) []*MapFolder {
	rank := func(f *MapFolder) int {
		if i := slices.IndexFunc(p.Maps, func(m BuiltinMap) bool { return m.Slug == f.Slug }); i >= 0 {
			return i
		}
		return len(p.Maps)
	}
	out := slices.Clone(folders)
	slices.SortStableFunc(out, func(a, b *MapFolder) int { return cmp.Compare(rank(a), rank(b)) })
	return out
}

// missing — адреса карт описи, чьих папок нет среди папок inBase.
func (p BuiltinProject) missing(inBase []*MapFolder) []string {
	out := []string{}
	for _, m := range p.Maps {
		if !slices.ContainsFunc(inBase, func(f *MapFolder) bool { return f.Slug == m.Slug }) {
			out = append(out, m.Slug)
		}
	}
	return out
}
