package douyin

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

// Errores centinela: permiten distinguir con errors.Is los casos "esperados"
// (sala offline, sin datos) de los fallos reales de parseo.
var (
	// No se encontró ningún script con datos de streamStore.
	ErrNoStreamData = errors.New("no se encontraron datos de streamStore en la respuesta")

	// Se esperaba exactamente un objeto con la clave "state".
	ErrUnexpectedState = errors.New(`se esperaba exactamente un objeto con la clave "state"`)

	// La sala no está en vivo (status != 2).
	ErrRoomNotLive = errors.New("la sala no está en vivo")
)

// Mayor peso = mejor calidad. El resultado se ordena de menor a mayor peso.
// Las claves que no estén en el mapa tienen peso 0 (quedan primero).
var qualityWeights = map[string]float64{
	"full_hd1": math.Inf(1),
	"hd1":      8000,
	"sd2":      2000,
	"sd1":      1000,
}

var (
	// Equivalente a /self\.__pace_f\.push\(\[\d+,("\w+:.+?")]\)<\/script>/gs
	// (?s) = flag "s" de JS (el punto también coincide con saltos de línea).
	paceFRegex = regexp.MustCompile(`(?s)self\.__pace_f\.push\(\[\d+,("\w+:.+?")\]\)</script>`)

	// Equivalente a /\w+:/g
	keyPrefixRegex = regexp.MustCompile(`\w+:`)
)

// --- Estructuras para decodificar el JSON ---

type streamURL struct {
	FlvPullURL map[string]string `json:"flv_pull_url"`
}

type liveRoom struct {
	Status    int       `json:"status"`
	IDStr     string    `json:"id_str"`
	Title     string    `json:"title"`
	Owner     any       `json:"owner"`
	StreamURL streamURL `json:"stream_url"`
}

type streamState struct {
	RoomStore struct {
		RoomInfo struct {
			Room liveRoom `json:"room"`
		} `json:"roomInfo"`
	} `json:"roomStore"`
}

// RoomData agrupa toda la información extraída de la sala.
// Hoy getQualities solo usa StreamsData, pero se conserva el resto para uso futuro.
type RoomData struct {
	Status int
	// Si Status != 2, los siguientes campos no existen.
	IDStr       string
	Title       string
	Owner       any
	StreamsData map[string]string
}

// sortByWeight devuelve una copia ordenada (de menor a mayor peso) sin mutar el original.
func sortByWeight(arr []string, weights map[string]float64) []string {
	sorted := make([]string, len(arr))
	copy(sorted, arr)

	sort.SliceStable(sorted, func(i, j int) bool {
		return weights[sorted[i]] < weights[sorted[j]]
	})

	return sorted
}

func GetInitialStreamData(respContent string) ([]string, int, error) {
	matches := paceFRegex.FindAllStringSubmatch(respContent, -1)

	var n []string
	for _, m := range matches {
		item := m[1]
		if strings.Contains(item, "state") && strings.Contains(item, "streamStore") {
			n = append(n, item)
		}
	}

	if len(n) == 0 {
		return nil,0, ErrNoStreamData
	}

	// Tomar el último elemento y limpiarlo
	cleanTxt := keyPrefixRegex.ReplaceAllString(n[len(n)-1], "")

	// Parsear el string anidado
	var nestedData string
	if err := json.Unmarshal([]byte(cleanTxt), &nestedData); err != nil {
		return nil,0, fmt.Errorf("parseando string anidado: %w", err)
	}

	// nestedData contiene un array de objetos JSON.
	// Algunos elementos son strings puros y otros null;
	// nos quedamos solo con los objetos cuya clave sea "state".
	var arr []json.RawMessage
	if err := json.Unmarshal([]byte(nestedData), &arr); err != nil {
		return nil,0, fmt.Errorf("parseando array de objetos: %w", err)
	}

	var validStates []json.RawMessage
	for _, raw := range arr {
		var obj map[string]json.RawMessage
		// Falla con strings, números y arrays; con null deja obj en nil.
		if err := json.Unmarshal(raw, &obj); err != nil {
			continue
		}
		if stateRaw, ok := obj["state"]; ok {
			validStates = append(validStates, stateRaw)
		}
	}

	if len(validStates) != 1 {
		return nil,0, fmt.Errorf("%w: se encontraron %d", ErrUnexpectedState, len(validStates))
	}

	var state streamState
	if err := json.Unmarshal(validStates[0], &state); err != nil {
		return nil,0, fmt.Errorf("parseando state: %w", err)
	}

	room := state.RoomStore.RoomInfo.Room

	if room.Status != 2 {
		return nil,0, fmt.Errorf("%w (status = %d)", ErrRoomNotLive, room.Status)
	}

	data := RoomData{
		Status: room.Status,

		// Si status != 2, estos campos no existen.
		IDStr:       room.IDStr,
		Title:       room.Title,
		Owner:       room.Owner,
		StreamsData: room.StreamURL.FlvPullURL,
	}

	qualities := make([]string, 0, len(data.StreamsData))
	for k := range data.StreamsData {
		qualities = append(qualities, strings.ToLower(k))
	}

	// Los mapas de Go no conservan el orden de inserción (los objetos de JS sí),
	// así que se ordena alfabéticamente primero para que el resultado sea determinista.
	sort.Strings(qualities)

	return sortByWeight(qualities, qualityWeights), 2, nil
}

