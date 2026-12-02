package layertool

import "os"

// FailDirSync — сброс папок на диск у t отказывает с err: так тест видит запись, у которой отказал сброс папки.
func FailDirSync(t *Tool, err error) { t.syncDir = func(*os.File) error { return err } }
