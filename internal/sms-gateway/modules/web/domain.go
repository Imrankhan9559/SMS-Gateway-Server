package web

import "time"

type Session struct {
	UserID    string
	ExpiresAt time.Time
}

type IncomingMessageInput struct {
	ExtID      string
	DeviceID   string
	Sender     string
	Recipient  *string
	Message    string
	SimNumber  *uint8
	ReceivedAt time.Time
}

type IncomingMessage struct {
	ID         uint64
	ExtID      string
	DeviceID   string
	Sender     string
	Recipient  *string
	Message    string
	SimNumber  *uint8
	ReceivedAt time.Time
	CreatedAt  time.Time
}

func newIncomingMessage(model *incomingMessageModel) IncomingMessage {
	return IncomingMessage{
		ID:         model.ID,
		ExtID:      model.ExtID,
		DeviceID:   model.DeviceID,
		Sender:     model.Sender,
		Recipient:  model.Recipient,
		Message:    model.Message,
		SimNumber:  model.SimNumber,
		ReceivedAt: model.ReceivedAt,
		CreatedAt:  model.CreatedAt,
	}
}
