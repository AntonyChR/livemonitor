package tiktok

import (
	"encoding/json"
	"sort"
	"strings"
)

var qualityWeights = map[string]int{
	"ao":     0,
	"auto":   200,
	"ld":     300,
	"sd":     400,
	"hd":     500,
	"hd_60":  600,
	"uhd":    700,
	"uhd_60": 800,
	"origin": 1000000,
}

var protocolOrder = map[string]int{
	"flv": 10,
}

var codecOrder = map[string]int{
	"h264": 1,
	"h265": 2,
}

var codecAliases = map[string]string{
	"avc":  "h264",
	"hevc": "h265",
}

type Stream struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type StreamData2 struct {
	Main *struct {
		FLV       string `json:"flv"`
		SDKParams string `json:"sdk_params"`
	} `json:"main"`
}

type SDKParams struct {
	VCodec  string `json:"VCodec"`
	VCodec2 string `json:"v_codec"`
}

type StreamResponse struct {
	Data map[string]json.RawMessage `json:"data"`
}

// getStreamData extracts FLV streams from a JSON string.
func getStreamData(value string, defaultCodec string) []Stream {
	streams := []Stream{}

	if value == "" {
		return streams
	}

	var response StreamResponse

	if err := json.Unmarshal([]byte(value), &response); err != nil {
		return streams
	}

	if response.Data == nil {
		return streams
	}

	for quality, rawStream := range response.Data {
		var streamData StreamData2

		if err := json.Unmarshal(rawStream, &streamData); err != nil {
			return []Stream{}
		}

		// All-or-nothing behavior.
		if streamData.Main == nil {
			return []Stream{}
		}

		var sdkParams SDKParams

		if err := json.Unmarshal(
			[]byte(streamData.Main.SDKParams),
			&sdkParams,
		); err != nil {
			return []Stream{}
		}

		codec := sdkParams.VCodec

		if codec == "" {
			codec = sdkParams.VCodec2
		}

		if codec == "" {
			codec = defaultCodec
		}

		codec = strings.ToLower(codec)

		if alias, ok := codecAliases[codec]; ok {
			codec = alias
		}

		// Only FLV is supported.
		for protocol := range protocolOrder {
			var url string

			switch protocol {
			case "flv":
				url = streamData.Main.FLV
			}

			if url == "" {
				continue
			}

			streams = append(streams, Stream{
				Name: codec + "_" + quality,
				URL:  url,
			})
		}
	}

	return streams
}

// streamWeight calculates the priority of a stream.
func streamWeight(name string) int {
	parts := strings.SplitN(name, "_", 2)

	codec := parts[0]
	quality := ""

	if len(parts) > 1 {
		quality = parts[1]
	}

	weight, ok := qualityWeights[quality]

	if !ok || weight == 0 {
		return 0
	}

	return weight +
		protocolOrder["flv"] +
		codecOrder[codec]
}

// formatQualities sorts and formats stream qualities.
func formatQualities(qualities []string) []string {
	sorted := append([]string(nil), qualities...)

	// Stable sorting preserves the original order for equal weights.
	sort.SliceStable(sorted, func(i, j int) bool {
		return streamWeight(sorted[i]) <
			streamWeight(sorted[j])
	})

	/*
		ranked := make([]string, 0, len(sorted))

		for _, name := range sorted {
			if streamWeight(name) != 0 {
				ranked = append(ranked, name)
			}
		}

		var worst, best string

		if len(ranked) > 0 {
			worst = ranked[0]
			best = ranked[len(ranked)-1]
		}

		formatted := make([]string, 0, len(sorted))

		for _, name := range sorted {
			switch {
			case worst != "" && name == worst:
				formatted = append(formatted, name+" (worst)")

			case best != "" && name == best:
				formatted = append(formatted, name+" (best)")

			default:
				formatted = append(formatted, name)
			}
		}
	*/

	return sorted
}

// getQualities combines H264 and H265 streams,
// removes duplicates and returns the ranked qualities.
func getQualities(streamData string, hevcStreamData string) []string {
	streams := append(
		getStreamData(streamData, "h264"),
		getStreamData(hevcStreamData, "h265")...,
	)

	seen := make(map[string]bool)
	qualities := make([]string, 0, len(streams))

	for _, stream := range streams {
		if seen[stream.Name] {
			continue
		}

		seen[stream.Name] = true
		qualities = append(qualities, stream.Name)
	}

	return formatQualities(qualities)
}
