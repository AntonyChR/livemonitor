# Monitor y Grabador de Directos multiplataforma (Versión en Go)

Backend robusto y concurrente en Go para el monitoreo y grabación automática de directos. Actualmente incluye el cliente de Douyin y una arquitectura de plataformas extensible: añadir otra plataforma compatible con Streamlink requiere únicamente implementar un cliente del contrato genérico. Incluye una interfaz gráfica nativa construida con MyGo y un modo CLI sin interfaz para operar como servicio autónomo.

---

## 1. Requisitos del Sistema

- **Sistema Operativo**: Linux (x86_64 o ARM64).
- **Go**: Versión 1.27.3 o superior.
- **GTK 3**: necesario para la interfaz gráfica nativa (`libgtk-3`).
- **libayatana-appindicator3**: necesario para el icono de la bandeja del sistema.
- **Herramientas en `PATH`**:
  - `ffmpeg` (versión 4.x o superior con soporte MP4).
  - `streamlink` (versión 5.x o superior, con el plugin de cada plataforma que se vaya a monitorizar).
  - `ffprobe` (necesario para pruebas de integración).
  - `notify-send` y `paplay` (opcionales; utilizados para notificaciones y alertas sonoras de escritorio).

---

## 2. Compilación e Instalación

El proyecto usa [MyGo](https://github.com/egoist/mygo) para la UI nativa. Las dependencias se resuelven con los módulos de Go:

### Compilación rápida con `make`:
```bash
make build
```
`make build` compila el binario `cmd/recorder`, que embebe la interfaz web HTML/CSS/JS de `internal/http/webdist`. El ejecutable resultante se genera en `build/debug/monitor`.

### Compilación directa con `go`:
```bash
go build -o bin/recorder ./cmd/recorder
```

---

## 3. Configuración

### Archivo de configuración (`settings.json`)
La ruta de grabaciones, la calidad y el archivo de usuarios se guardan como JSON en:

```text
$XDG_CONFIG_HOME/live-recorder/settings.json
# o, si XDG_CONFIG_HOME no está definido:
~/.config/live-recorder/settings.json
```

Ejemplo:

```json
{
  "output_directory": "/home/usuario/solid/videos",
  "quality": "sd1",
  "default_platform": "douyin",
  "user_list_file": "/home/usuario/users.toml",
  "minimize_to_tray": false,
  "recording_retry_count": 3,
  "recording_retry_delay_seconds": 5
}
```

`default_platform` se usa cuando un usuario del archivo TOML omite la plataforma. La precedencia es: valores por defecto, luego `settings.json` y por último los flags de línea de comandos. Los cambios hechos en la pestaña **Configuración** se escriben inmediatamente en este archivo.

### Archivo de usuarios (`users.toml`)
El backend lee la lista de usuarios en cada ronda de monitoreo. La ruta por defecto es `~/users.toml` y puede cambiarse con `-users` o desde la pestaña **Configuración**. El formato es TOML:

```toml
[[users]]
id = "7513525489341449273"
alias = "user1"
should_record = true
platform = "douyin"

[[users]]
id = "999999"
alias = "gasita"
should_record = false
platform = "tiktok"
```

- Cada entrada `[[users]]` admite `id`, `alias`, `should_record` y `platform`.
- `platform` es opcional; si se omite se usa `default_platform`.
- El `id` se valida según la plataforma (Douyin exige solo dígitos, TikTok nombres de usuario).
- El `alias` puede contener espacios.
- Un mismo `id` puede existir en plataformas distintas; la identidad es `platform + id`.
- Si se detecta una identidad duplicada o TOML inválido al inicio, el programa se detiene. Durante la ejecución, se conserva la última configuración válida y se notifica la advertencia.
- Cambiar `should_record` a `false` o eliminar un usuario evita nuevas grabaciones, pero **no** interrumpe las que estén actualmente en curso.

---

## 4. Ejecución

### Modos de ejecución

La aplicación arranca por defecto en modo gráfico (`ui`):

```bash
./bin/recorder -users ./users.toml
```

Para ejecutar sin interfaz, igual que el backend original:

```bash
./bin/recorder -mode cli -users ./users.toml
```

Para ejecutar la interfaz web embebida:

```bash
./build/debug/monitor -mode ui-web -addr 127.0.0.1:8080 -users ./users.toml
```

El servidor sirve la interfaz web HTML/CSS/JS embebida y la API HTTP en `http://127.0.0.1:8080`.

Si el inicio de una grabación falla, se reintenta automáticamente según el número de reintentos y los segundos entre intentos configurados (por defecto 3 reintentos cada 5 segundos).

Al marcar «Minimizar al cerrar», cerrar la ventana oculta la aplicación en la bandeja del sistema; desde su menú se puede volver a abrir o cerrar definitivamente.

En ambos modos se buscará el archivo de usuarios en la ruta indicada o en `~/users.toml`, se usará una pausa de 120 segundos entre rondas y las grabaciones se guardarán en `~/solid/videos`. La carpeta, la calidad y el archivo de usuarios se recuerdan en `settings.json`.

La ventana de la UI muestra:
- **Usuarios**: alias, plataforma, estado de directo, estado de grabación con temporizador `hh:mm:ss`, selector de calidad por usuario activo, grabación automática y acciones de iniciar/detener.
- **Añadir usuario**: selector de plataforma (cuando hay más de una registrada), alias e ID de usuario.
- **Configuración**: carpeta de grabaciones, archivo de usuarios, calidad de respaldo, reintentos de grabación y opción «Minimizar al cerrar», con sus selectores correspondientes.
- **Barra inferior**: número de usuarios, grabaciones activas, usuarios en directo y acceso a la carpeta de grabaciones.

### Argumentos posicionales (compatibilidad con la versión TypeScript):
```bash
./bin/recorder [intervalo_segundos] [ruta_users.toml]
# Ejemplo:
./bin/recorder 60 ./users.toml
```

### Opciones por flags:
```bash
./bin/recorder -mode cli -interval 60 -users ./users.toml -output /ruta/a/videos -quality sd1 -notify=true
```

| Flag | Descripción | Valor por defecto |
|---|---|---|
| `-mode` | Modo de ejecución: `ui`, `cli`, `cli-int` o `ui-web` | `cli` |
| `-addr` | Dirección HTTP para el modo `ui-web` | `127.0.0.1:8080` |
| `-interval` | Pausa en segundos tras cada ronda de consultas | `120` |
| `-users` | Ruta al archivo de usuarios TOML | `~/users.toml` |
| `-output` | Directorio de destino para las grabaciones | `~/solid/videos` |
| `-quality` | Calidad de respaldo si la plataforma no informa calidades | `"sd1"` |
| `-notify` | Habilitar notificaciones de escritorio | `true` |

---

## 5. Ejecución de Pruebas

El proyecto cuenta con una completa suite de pruebas unitarias y de integración:

### Ejecutar todas las pruebas:
```bash
make test
# O directamente:
go test -v ./...
```

### Ejecutar con el detector de condiciones de carrera:
```bash
make test-race
# O directamente:
go test -v -race ./...
```

### Análisis estático con `go vet`:
```bash
make vet
```

### Prueba de integración con procesos reales:
La prueba en `tests/integration_test.go` genera un stream sintético mediante FFmpeg lavfi, establece los pipes del sistema operativo, supervisa el progreso `out_time_us`, finaliza ordenadamente la grabación y valida el archivo MP4 mediante `ffprobe`:
```bash
go test -v ./tests/...
```

---

## 6. Diagnóstico y Observabilidad

### 6.1 Logging Estructurado
El backend utiliza la biblioteca estándar `log/slog`. Todos los logs se dirigen estrictamente a **`stderr` (`os.Stderr`)** con nivel estructurado, reservando `stdout` para la futura comunicación IPC:
- Mensajes de inicio y finalización de grabaciones con alias, PID y ruta de salida.
- Errores de consulta etiquetados por usuario.
- Notificaciones de watchdog de inactividad o falta de progreso inicial.

### 6.2 Códigos de Salida y Cierre Limpio
- Ante señales `SIGINT` (Ctrl+C) o `SIGTERM`:
  1. Se cancelan las consultas de monitoreo activas.
  2. Se envía `SIGTERM` al grupo de procesos de Streamlink (`-pid`).
  3. Se espera a que FFmpeg reciba EOF y finalice la estructura MP4 (`moov atom`).
  4. Si se supera el tiempo límite configurado (`FinalizeTimeout`), se escala a `SIGTERM`/`SIGKILL`.
- **Código de salida 0**: Cierre normal y ordenado de todos los grabadores y monitores.
- **Código de salida 1**: Fallo de configuración inicial, ausencia de dependencias en PATH o cierre forzado tras agotar plazos.

---

## 7. Documentación Adicional

Para más detalles técnicos sobre el diseño interno del backend, consultar la carpeta `docs/`:

- [Arquitectura y Ciclos de Vida](docs/architecture.md): Diagramas de componentes, contrato de plataformas, supervisión de procesos, tuberías Unix y ciclo de vida de la aplicación.
- [Modelos de Estado y Contrato de Eventos](docs/state_models_and_events.md): Definición de `UserStatus`, `RecordingState`, `GlobalStatus` y catálogo de eventos fuertemente tipados.
- [Añadir una plataforma](docs/adding_platforms.md): Contrato `platform.Client`, registro y checklist para implementar una plataforma nueva.
- [Funcionalidades Preservadas y Decisiones Técnicas](docs/preserved_features_and_decisions.md): Comparativa exhaustiva respecto al backend en TypeScript, justificación de decisiones y posibles mejoras.
