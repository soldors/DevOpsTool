//go:build windows && amd64

package editor

import _ "embed"

//go:embed assets/amd64/Scintilla.dll
var scintillaDLL []byte

//go:embed assets/amd64/Lexilla.dll
var lexillaDLL []byte
