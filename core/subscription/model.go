package subscription

const CapabilityVersion = 1
const OmniSchemaVersion = 2

type Format string

const (
	FormatClashYAML Format = "clash-yaml"
	FormatURIList   Format = "uri-list"
	FormatBase64URI Format = "base64-uri"
	FormatXrayJSON  Format = "xray-json"
)

type EngineHint string

const (
	EngineBoth   EngineHint = "both"
	EngineMihomo EngineHint = "mihomo"
	EngineXray   EngineHint = "xray"
)

type Node struct {
	ID                  string         `json:"id"`
	Name                string         `json:"name"`
	Protocol            string         `json:"protocol"`
	Server              string         `json:"server"`
	Port                int            `json:"port"`
	Options             map[string]any `json:"options"`
	Rejection           string         `json:"rejection"`
	EngineHint          EngineHint     `json:"engineHint,omitempty"`
	DeclaredInsecureTLS bool           `json:"declaredInsecureTls,omitempty"`
}

type Result struct {
	CapabilityVersion int    `json:"capabilityVersion"`
	Format            Format `json:"format,omitempty"`
	Nodes             []Node `json:"nodes"`
	Duplicates        int    `json:"duplicates"`
}
