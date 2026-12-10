// Package member modela a los socios del gimnasio.
package member

// Member es un afiliado. DocumentID (cédula) es el identificador de ingreso (R2).
type Member struct {
	ID         int64  `json:"id"`
	DocumentID string `json:"document_id"`
	FullName   string `json:"full_name"`
	PhotoPath  string `json:"photo_path,omitempty"`
	CreatedAt  string `json:"created_at,omitempty"`
}
