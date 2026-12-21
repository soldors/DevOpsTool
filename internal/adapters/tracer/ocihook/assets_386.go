//go:build windows && 386

package ocihook

import _ "embed"

//go:embed assets/386/opstool_ocihook_386.dll
var hookAsset []byte

var injector386Asset []byte
var hook386Asset []byte
