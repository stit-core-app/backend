package finding

import "errors"

var (
	// ErrNotFound — проекта или находки с таким ключом нет в базе.
	ErrNotFound = errors.New("finding: not found")
	// ErrInvalid — прогон аудита или ответ не по форме: аудит не скилл аудита, лучей нет или больше предела, луч
	// check, луч находки вне лучей прогона, тяжесть или текст не по форме, повтор ключа, сверх предела.
	ErrInvalid = errors.New("finding: invalid run or answer")
	// ErrWhyRequired — «принята» или «ложная» без причины.
	ErrWhyRequired = errors.New("finding: answer without a reason")
	// ErrAnswerNotAllowed — ответ на ошибку проверки карты или на правило, которое закрывает действие: их не решают.
	ErrAnswerNotAllowed = errors.New("finding: the finding is not closed by an answer")
	// ErrInvalidFile — файл находок не по схеме общего контекста: лишний ключ, чужой тип, нет обязательного,
	// состояние без ответа или ответ без причины, повтор ключа или адрес другой карты.
	ErrInvalidFile = errors.New("finding: invalid findings file")
	// ErrFormatVersionMismatch — номер формата общего контекста в файле находок не тот, что знает приложение.
	ErrFormatVersionMismatch = errors.New("finding: context format unknown to the application")
)
