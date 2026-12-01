package user

import "time"

// Subject не экспортируется: потребитель держит свою константу (rule events-and-messaging).
const (
	subjectUserUpdated = "user.events.updated"
	subjectUserDeleted = "user.events.deleted"
)

type UserUpdated struct {
	ID string
	At time.Time
}

type UserDeleted struct {
	ID string
	At time.Time
}
