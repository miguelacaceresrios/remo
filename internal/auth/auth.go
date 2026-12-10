// Package auth modela los operadores del sistema y la auditoría.
package auth

// User es un operador (recepción / admin). Toda acción sensible queda atada a uno.
type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"` // recepcion | admin
}
