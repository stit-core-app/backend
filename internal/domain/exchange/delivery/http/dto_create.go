package http

type ExchangeCreateMapInput struct {
	ID   string `doc:"ID проекта" maxLength:"64" path:"id"`
	Body struct {
		Name      string              `json:"name"               doc:"Название процесса: из него — адрес карты транслитом"                                                                                             maxLength:"200"                                       minLength:"1"`
		Modality  string              `json:"modality"           doc:"Модальность карты"                                                                                                                               enum:"как есть,как будет,гибрид"`
		Purpose   string              `json:"purpose,omitempty"  doc:"Цель картирования: зачем эта карта; пусто — поля в паспорте нет"                                                                                 maxLength:"4000"`
		Boundary  ExchangeMapBoundary `json:"boundary,omitempty" doc:"Граница процесса; пустые края в паспорт не идут"`
		Context   string              `json:"context,omitempty"  doc:"Контекст создания: домен, как сейчас, ключевые проблемы"                                                                                         maxLength:"4000"`
		Pair      string              `json:"pair,omitempty"     doc:"Адрес парной карты другой модальности в этом проекте"                                                                                            maxLength:"100"                                       pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
		Actor     string              `json:"actor,omitempty"    doc:"Первая дорожка-актор; пусто — «Потребитель»"                                                                                                     maxLength:"100"`
		RequestID string              `json:"request_id"         doc:"Ключ запроса — новый UUID на карту: повтор с ним и тем же телом отдаёт ту же карту"                                                              format:"uuid"`
	}
}

type ExchangeMapBoundary struct {
	Start string `json:"start,omitempty" doc:"С чего процесс начинается"                       maxLength:"4000"`
	End   string `json:"end,omitempty"   doc:"Чем процесс кончается"                           maxLength:"4000"`
}

type ExchangeCreateMapOutput struct {
	Body struct {
		Data ExchangeMapCardView `json:"data"`
	}
}
