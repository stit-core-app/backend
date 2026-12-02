package layeryaml

import "errors"

// ErrUnsupported — в дереве то, чего файлы слоя не пишут: корень не отображение, слияние «<<», ключ не строка, свой
// тег, текст не в UTF-8, вложение глубже maxDepth — псевдоним сам на себя — или текст больше maxSize.
var ErrUnsupported = errors.New("layeryaml: node the layer files do not write")
