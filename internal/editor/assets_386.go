//go:build windows && 386

package editor

import _ "embed"

//go:embed assets/386/Scintilla.dll
var scintillaDLL []byte

//go:embed assets/386/Lexilla.dll
var lexillaDLL []byte
