//go:build windows && amd64

package ocihook

import _ "embed"

//go:embed assets/amd64/opstool_ocihook_amd64.dll
var hookAsset []byte

//go:embed assets/amd64/opstool_ociinject_386.exe
var injector386Asset []byte

//go:embed assets/386/opstool_ocihook_386.dll
var hook386Asset []byte
