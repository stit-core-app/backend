package project

// ConnectProjectInput — организация форка, имя заказчика и путь к форку на этом устройстве.
type ConnectProjectInput struct {
	Org      string
	Name     string
	Strategy string
}
