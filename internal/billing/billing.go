// Package billing modela la caja: pagos que no se borran, se anulan (R5).
package billing

// Payment es un abono/recibo. Un pago no se elimina: se anula con motivo y usuario.
type Payment struct {
	ID         int64  `json:"id"`
	MemberID   int64  `json:"member_id"`
	Amount     int    `json:"amount"` // COP, entero
	PaidAt     string `json:"paid_at"`
	Voided     bool   `json:"voided"`
	VoidReason string `json:"void_reason,omitempty"`
	UserID     int64  `json:"user_id,omitempty"`
}
