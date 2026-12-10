# Añadir una plataforma

El núcleo de la aplicación no conoce ninguna plataforma concreta. Todo el
acoplamiento vive en `internal/platform/<plataforma>`, que implementa el
contrato `platform.Client`.

Streamlink sigue siendo el extractor común: el cliente de la plataforma
devuelve la URL de la página del directo y el grabador ejecuta
`streamlink --stdout <url> <calidad>`.

## 1. Contrato

```go
// internal/platform/contract.go
type Client interface {
    ID() string
    Name() string
    ValidateUserID(userID string) error
    GetLiveStatus(ctx context.Context, userID string) (LiveStatus, []string, error)
    GetLiveURL(ctx context.Context, userID string) (string, error)
}

type LiveStatus struct {
    State domain.LiveState
}
```

Responsabilidades de cada método:

| Método | Responsabilidad |
|---|---|
| `ID` | Identificador estable que se guarda en `users.toml`, por ejemplo `twitch`. |
| `Name` | Nombre visible en la UI, por ejemplo `Twitch`. |
| `ValidateUserID` | Validación específica del ID (numérico, login, UUID, etc.). |
| `GetLiveStatus` | Consultar si el usuario está en directo y devolver las calidades disponibles. |
| `GetLiveURL` | Resolver la URL de página que Streamlink puede consumir para un usuario. |

## 2. Pasos

1. Crear `internal/platform/<plataforma>/client.go`.
2. Implementar `platform.Client`.
3. Añadir tests del parseo, la validación y la resolución de URL.
4. Registrar el cliente en `cmd/recorder/main.go`.

```go
registry, err := platform.NewRegistry(settings.DefaultPlatform,
    douyin.NewClient(settings.RequestTimeout),
    twitch.NewClient(settings.RequestTimeout), // nueva plataforma
)
```

No hay que tocar monitor, grabador, configuración, GUI ni IPC.

## 3. Ejemplo mínimo

```go
package twitch

import (
    "context"
    "fmt"
    "strings"
    "time"

    "live-recorder/internal/domain"
    "live-recorder/internal/platform"
)

type client struct {
    baseURL string
}

func NewClient(timeout time.Duration) platform.Client {
    return &client{baseURL: "https://www.twitch.tv"}
}

func (c *client) ID() string   { return "twitch" }
func (c *client) Name() string { return "Twitch" }

func (c *client) ValidateUserID(userID string) error {
    userID = strings.TrimSpace(userID)
    if userID == "" || strings.ContainsAny(userID, " \t\r\n/") {
        return fmt.Errorf("nombre de usuario de Twitch inválido")
    }
    return nil
}

func (c *client) GetLiveStatus(ctx context.Context, userID string) (platform.LiveStatus, []string, error) {
    // Consultar la API o la página de Twitch y devolver, por ejemplo:
    // platform.LiveStatus{State: domain.LiveStateLive}, []string{"worst", "best"}, nil
    // o platform.LiveStatus{State: domain.LiveStateOffline}, []string{"worst", "best"}, nil.
    _ = ctx
    _ = userID
    return platform.LiveStatus{State: domain.LiveStateOffline}, []string{"worst"}, nil
}

func (c *client) GetLiveURL(ctx context.Context, userID string) (string, error) {
    _ = ctx
    return c.baseURL + "/" + userID, nil
}
```

## 4. Configuración de usuarios

Formato canónico:

```toml
[[users]]
id = "nombreusuario"
alias = "usuario1"
should_record = true
platform = "twitch"

[[users]]
id = "7513525489341449273"
alias = "usuario2"
should_record = false
platform = "douyin"
```

Si se omite `platform`, se usa `default_platform` de `settings.json`.

La identidad interna es `domain.UserKey{Platform, ID}`, por lo que el mismo ID
puede repetirse en plataformas distintas.

## 5. Checklist

- [ ] Implementar `platform.Client`.
- [ ] Validar el ID con las reglas de la plataforma.
- [ ] Devolver `domain.LiveStateLive`/`domain.LiveStateOffline` correctamente.
- [ ] Devolver una URL compatible con el plugin de Streamlink.
- [ ] Registrar el cliente en el composition root.
- [ ] Añadir la plataforma al README si requiere un plugin extra de Streamlink.
- [ ] Ejecutar `go test ./...`, `go test -race ./...` y `go vet ./...`.
