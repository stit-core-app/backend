package exchange

import "errors"

var (
	ErrNotFound = errors.New("exchange: project not found")
	// ErrMapNotFound — карты нет в базе проекта: её нет в форке или она не загружена.
	ErrMapNotFound = errors.New("exchange: map not found")
	// ErrStrategyUnavailable — папка проектов не задана, форк проекта пропал, вне её или не читается.
	ErrStrategyUnavailable = errors.New("exchange: strategy unavailable")
	// ErrFormatVersionMismatch — формат слоя или общего контекста в форке не тот, что знают приложение и утилита образа.
	ErrFormatVersionMismatch = errors.New("exchange: layer format unknown to the application")
	// ErrLayerCheckFailed — утилита слоя нашла в карте ошибки: карта в базу не попала.
	ErrLayerCheckFailed = errors.New("exchange: layer check found errors in the map")
	// ErrLayerUtilityFailed — утилита слоя не отработала: сбой, таймаут или вывод не по контракту.
	ErrLayerUtilityFailed = errors.New("exchange: layer utility failed")
	// ErrInvalidMapFiles — файлы карты не по схемам слоя, битая ссылка внутри карты или файл не читается.
	ErrInvalidMapFiles = errors.New("exchange: map files are not by the layer schemas")
	// ErrFilesChanged — файлы карты менялись, пока шла загрузка, или папку карты загрузил другой запрос.
	ErrFilesChanged = errors.New("exchange: map files changed while loading")
)
