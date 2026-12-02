package settings

import "time"

type TodosScan struct {
	StartedAt time.Time `json:"started_at"`
	State     string    `json:"state"`
	NextPage  int       `json:"next_page"`
	Pages     int       `json:"pages"`
	Bytes     int64     `json:"bytes"`
	Limited   bool      `json:"limited"`
}
