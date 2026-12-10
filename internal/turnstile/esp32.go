package turnstile

// ESP32 controlará el torniquete real: el servicio le envía la orden de abrir
// y el ESP32 acciona el relé un único pulso. Pendiente de implementar en v0.2
// (ver firmware/esp32/). Se deja el esqueleto para fijar la interfaz.
type ESP32 struct {
	// Endpoint es la dirección del ESP32 en la red local, p. ej. "192.168.1.50".
	Endpoint string
	// PulseMillis es la duración del pulso de apertura del relé.
	PulseMillis int
}

func NewESP32(endpoint string) *ESP32 {
	return &ESP32{Endpoint: endpoint, PulseMillis: 300}
}

func (e *ESP32) Open() error {
	// TODO(v0.2): POST al ESP32 para accionar el relé un único pulso.
	return ErrNotImplemented
}

func (e *ESP32) Name() string { return "esp32" }
