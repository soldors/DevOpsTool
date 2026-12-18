package apicfg

import "encoding/json"

type postmanDoc struct {
	Info struct {
		Name string `json:"name"`
	} `json:"info"`
	Item     []postmanItem `json:"item"`
	Variable []postmanKV   `json:"variable"`
}

type postmanItem struct {
	Name    string          `json:"name"`
	Item    []postmanItem   `json:"item"`
	Request json.RawMessage `json:"request"`
}

type postmanRequest struct {
	Method string          `json:"method"`
	URL    json.RawMessage `json:"url"`
	Header []postmanKV     `json:"header"`
	Body   struct {
		Mode       string      `json:"mode"`
		Raw        string      `json:"raw"`
		Urlencoded []postmanKV `json:"urlencoded"`
		Formdata   []postmanKV `json:"formdata"`
	} `json:"body"`
}

type postmanKV struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Type     string `json:"type"`
	Disabled bool   `json:"disabled"`
}

type openDoc struct {
	OpenAPI  string   `json:"openapi"`
	Swagger  string   `json:"swagger"`
	Host     string   `json:"host"`
	BasePath string   `json:"basePath"`
	Schemes  []string `json:"schemes"`
	Info     struct {
		Title string `json:"title"`
	} `json:"info"`
	Servers []struct {
		URL string `json:"url"`
	} `json:"servers"`
	Paths map[string]map[string]json.RawMessage `json:"paths"`
}

type openOperation struct {
	Summary     string          `json:"summary"`
	OperationID string          `json:"operationId"`
	Parameters  []openParameter `json:"parameters"`
	RequestBody *openBody       `json:"requestBody"`
}

type openParameter struct {
	Name     string         `json:"name"`
	In       string         `json:"in"`
	Required bool           `json:"required"`
	Example  any            `json:"example"`
	Default  any            `json:"default"`
	Schema   map[string]any `json:"schema"`
}

type openBody struct {
	Content map[string]struct {
		Example any            `json:"example"`
		Schema  map[string]any `json:"schema"`
	} `json:"content"`
}
