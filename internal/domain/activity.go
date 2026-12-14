package domain

import "time"

type ActivityType string

const (
	ActivityObjectBusy     ActivityType = "object_busy"
	ActivityObjectReleased ActivityType = "object_released"
)

// Activity is an append-only audit record of a state change. ActorID is the
// authenticated user who triggered it; an empty actor means the system.
type Activity struct {
	ID        string
	Type      ActivityType
	ObjectID  string
	ActorID   string
	Detail    string
	CreatedAt time.Time
}
