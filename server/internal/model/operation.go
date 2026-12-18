package model

import "time"

// Operation is the audit record of a batch action. It never stores env values,
// SSH passwords or other secrets.
type Operation struct {
	ID        uint      `gorm:"primaryKey" json:"-"`
	Action    string    `gorm:"size:32;not null" json:"-"`
	Targets   []string  `gorm:"serializer:json;type:text" json:"-"`
	Status    string    `gorm:"size:16;not null" json:"-"`
	Detail    string    `gorm:"size:1024" json:"-"`
	CreatedAt time.Time `json:"-"`
}

// TableName pins the table name.
func (Operation) TableName() string { return "operations" }

// OperationView is the API representation of an audit record.
type OperationView struct {
	ID        uint      `json:"id"`
	Action    string    `json:"action"`
	Targets   []string  `json:"targets"`
	Status    string    `json:"status"`
	Detail    string    `json:"detail"`
	CreatedAt time.Time `json:"created_at"`
}

// View converts an audit record into its API representation.
func (o *Operation) View() OperationView {
	targets := o.Targets
	if targets == nil {
		targets = []string{}
	}
	return OperationView{
		ID:        o.ID,
		Action:    o.Action,
		Targets:   targets,
		Status:    o.Status,
		Detail:    o.Detail,
		CreatedAt: o.CreatedAt.UTC().Truncate(time.Second),
	}
}
