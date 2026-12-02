package project

import (
	"cmp"
	"slices"
)

// BuiltinCatalog — опись встроенного проекта из образа приложения: организация, имя, папка проекта в папке данных
// приложения и карты по порядку перечня. Root пусто — встроенного проекта на этом устройстве нет.
type BuiltinCatalog struct {
	Org  string
	Name string
	Root string
	Maps []BuiltinMap
}

// BuiltinMap — карта описи: адрес, доступ и карта ли это по умолчанию — она первой в перечне карт каждого проекта.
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

// access — доступ новой папки карты slug встроенного проекта: по описи, карта вне описи правится.
func (c BuiltinCatalog) access(slug string) (Access, string) {
	i := slices.IndexFunc(c.Maps, func(m BuiltinMap) bool { return m.Slug == slug })
	if i >= 0 && c.Maps[i].Access == AccessReadOnly {
		return AccessReadOnly, builtinReason
	}
	return AccessEditable, ""
}

// defaultSlug — адрес карты по умолчанию; пусто — её в описи нет.
func (c BuiltinCatalog) defaultSlug() string {
	i := slices.IndexFunc(c.Maps, func(m BuiltinMap) bool { return m.Default })
	if i < 0 {
		return ""
	}
	return c.Maps[i].Slug
}

// order — папки встроенного проекта по порядку описи; папки вне описи — за ними в прежнем порядке.
func (c BuiltinCatalog) order(folders []*MapFolder) []*MapFolder {
	rank := func(f *MapFolder) int {
		if i := slices.IndexFunc(c.Maps, func(m BuiltinMap) bool { return m.Slug == f.Slug }); i >= 0 {
			return i
		}
		return len(c.Maps)
	}
	out := slices.Clone(folders)
	slices.SortStableFunc(out, func(a, b *MapFolder) int { return cmp.Compare(rank(a), rank(b)) })
	return out
}

// missing — адреса карт описи, чьих папок нет среди папок inBase.
func (c BuiltinCatalog) missing(inBase []*MapFolder) []string {
	out := []string{}
	for _, m := range c.Maps {
		if !slices.ContainsFunc(inBase, func(f *MapFolder) bool { return f.Slug == m.Slug }) {
			out = append(out, m.Slug)
		}
	}
	return out
}
