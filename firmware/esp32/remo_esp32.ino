// Firmware ESP32 para el torniquete de Remo.
//
// Flujo:  teclado -> ESP32 -> Remo (HTTP) -> relé -> torniquete
//
//   1. El socio digita la cédula en el teclado matricial y presiona '#'.
//   2. El ESP32 hace POST /access a Remo con la cédula.
//   3. Si la respuesta es allowed=true, el ESP32 da UN único pulso al relé.
//   4. No hay reintentos: un intento a la vez; '#' repetidos se ignoran
//      mientras haya uno en curso.
//
// Pendiente (v0.2): completar WiFi, parseo JSON y lectura real del teclado.
// OJO: Remo v0.1 solo escucha en 127.0.0.1 y no expone esta ruta; ver docs/ARCHITECTURE.md.
// Este archivo fija el esqueleto y los pines; NO está probado en hardware.

#include <WiFi.h>
#include <HTTPClient.h>

// ---- Configuración (ajustar en la instalación) ----
static const char* WIFI_SSID = "";
static const char* WIFI_PASS = "";
static const char* REMO_URL  = "http://192.168.1.10:8787/access"; // IP del PC del gym

static const int RELAY_PIN   = 26;   // GPIO al relé del torniquete
static const int PULSE_MS    = 300;  // duración del pulso de apertura

bool busy = false; // un intento a la vez

void setup() {
  Serial.begin(115200);
  pinMode(RELAY_PIN, OUTPUT);
  digitalWrite(RELAY_PIN, LOW);

  WiFi.begin(WIFI_SSID, WIFI_PASS);
  while (WiFi.status() != WL_CONNECTED) {
    delay(300);
    Serial.print(".");
  }
  Serial.println("\nWiFi OK");
}

// Abre el torniquete un único pulso.
void pulseRelay() {
  digitalWrite(RELAY_PIN, HIGH);
  delay(PULSE_MS);
  digitalWrite(RELAY_PIN, LOW);
}

// Consulta a Remo si la cédula puede pasar. Devuelve true si abrió.
bool askRemo(const String& cedula) {
  if (WiFi.status() != WL_CONNECTED) return false;

  HTTPClient http;
  http.begin(REMO_URL);
  http.addHeader("Content-Type", "application/json");

  String body = "{\"document_id\":\"" + cedula + "\"}";
  int code = http.POST(body);
  String resp = http.getString();
  http.end();

  // TODO(v0.2): parsear JSON de verdad (ArduinoJson).
  bool allowed = (code == 200) && (resp.indexOf("\"allowed\":true") >= 0);
  return allowed;
}

void handleCedula(const String& cedula) {
  if (busy || cedula.length() == 0) return;
  busy = true;

  if (askRemo(cedula)) {
    pulseRelay();
    Serial.println("Ingreso permitido");
  } else {
    Serial.println("Ingreso denegado");
  }

  busy = false;
}

void loop() {
  // TODO(v0.2): leer teclado matricial; al recibir '#', llamar handleCedula(buffer).
  delay(10);
}
