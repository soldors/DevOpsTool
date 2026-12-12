package main

// Additional color roles for workspace surfaces, syntax, exported badges and
// Windows caption states. Values stay in the theme layer across both themes.
const (
	themeWhite                uint32 = 0xFFFFFF
	themeShadow               uint32 = 0x000000
	themeWarningMark          uint32 = 0xD97706
	themeWarningMarkDark      uint32 = 0xD29922
	rgbChannelMask            uint32 = 1<<24 - 1
	themeSSHKeyBadge          uint32 = 0x276887
	themeDarkControlOutline   uint32 = 0x334155
	themePGBadge              uint32 = 0x336791
	themeCaptionLight         uint32 = 0x374151
	themeLimitBadgeDarkBg     uint32 = 0x453412
	themeScrollbarLight       uint32 = 0x475569
	themeAPIMetricLatency     uint32 = 0xC87A1E
	themeAPIMetricBytes       uint32 = 0x7C5CD6
	themeFrameLight           uint32 = 0xC5CBD6
	themeSlate200             uint32 = 0xE2E8F0
	themeFrameDark            uint32 = 0x3B4252
	themeFrameDarkInactive    uint32 = 0x2B303B
	themeEditModifiedBg       uint32 = 0xFFF4D6
	themeEditAddedBg          uint32 = 0xE6F6E9
	themeEditRemovedBg        uint32 = 0xFDE8E9
	themeEditModifiedDarkBg   uint32 = 0x4A3B14
	themeEditAddedDarkBg      uint32 = 0x173A24
	themeEditRemovedDarkBg    uint32 = 0x461D22
	themeEditModifiedMark     uint32 = 0xD98A00
	themeEditRemovedStrike    uint32 = 0xB02A2A
	themeEditInvalidOutline   uint32 = 0xD02A2A
	themeWeakLocatorBg        uint32 = 0xE0A000
	themeWeakLocatorInk       uint32 = 0xB06A00
	themeSuccessMark          uint32 = 0x16A34A
	themeSlate900             uint32 = 0x0F172A
	themeIdleDot              uint32 = 0x8A93A2
	themeLimitBadgeBg         uint32 = 0xFEF3C7
	themeLimitBadgeInk        uint32 = 0x92400E
	themeLimitBadgeDarkInk    uint32 = 0xFCD34D
	themeSlate300             uint32 = 0xCBD5E1
	themeCaptionCloseHover    uint32 = 0xE81123
	themeCaptionClosePressed  uint32 = 0xC50F1F
	themeSlate800             uint32 = 0x1E293B
	themeAmberMarkDark        uint32 = 0xF59E0B
	themeFastQueryDark        uint32 = 0x4ADE80
	themeMediumQueryDark      uint32 = 0xFBBF24
	themeSlowQueryDark        uint32 = 0xF87171
	themeSyntaxCallDark       uint32 = 0xC792EA
	themeSyntaxCall           uint32 = 0x7C3AED
	themeSlate50              uint32 = 0xF8FAFC
	themeScrollbarDark        uint32 = 0x94A3B8
	themeDarkScrollbarSurface uint32 = 0x12171E
	themeCompletionColumn     uint32 = 0x0D9488
	themeSQLServerBadge       uint32 = 0x2563EB
	themeDeleteButton         uint32 = 0xC0392B
	themeDeleteButtonHover    uint32 = 0xA82B1F
	themeMySQLBadge           uint32 = 0x00758F
	themeMySQLBadgeTint       uint32 = 0x00A3B9
	themeSQLServerBadgeTint   uint32 = 0x3B82F6
	themeOracleBadge          uint32 = 0xC2410C
	themeOracleBadgeTint      uint32 = 0xF97316
	themeRedisBadge           uint32 = 0xA91D24
	themeRedisBadgeTint       uint32 = 0xDC382D
	themePGBadgeTint          uint32 = 0x4A86B8
	themeDarkTargetBottom     uint32 = 0x181E26
	themeLightTargetTop       uint32 = 0xFAFBFD
)

var lightWorkspace = wsPalette{Bg: rgb(0xEC, 0xEF, 0xF4), Surface: lightTheme.Workspace,
	Surface2: rgb(0xF8, 0xF9, 0xFB), Surface3: rgb(0xF1, 0xF3, 0xF7), Surface4: rgb(0xE9, 0xED, 0xF3),
	Border: rgb(0xD8, 0xDE, 0xE9), BorderStrong: rgb(0xCB, 0xD5, 0xE1),
	Text: rgb(0x11, 0x18, 0x27), Text2: rgb(0x4B, 0x55, 0x63), Text3: rgb(0x6B, 0x72, 0x80), Disabled: rgb(0x9C, 0xA3, 0xAF),
	Cyan: rgb(0x0E, 0x74, 0x90), RedHard: rgb(0xDC, 0x26, 0x26), Green: rgb(0x16, 0xA3, 0x4A)}
var darkWorkspace = wsPalette{Bg: rgb(0x0E, 0x12, 0x18), Surface: darkTheme.Workspace,
	Surface2: rgb(0x1B, 0x21, 0x2A), Surface3: rgb(0x20, 0x27, 0x33), Surface4: rgb(0x26, 0x2E, 0x3B),
	Border: rgb(0x25, 0x2D, 0x3A), BorderStrong: rgb(0x33, 0x3D, 0x4D),
	Text: rgb(0xE4, 0xE9, 0xF1), Text2: rgb(0x9B, 0xA7, 0xB8), Text3: rgb(0x6B, 0x76, 0x88), Disabled: rgb(0x5A, 0x66, 0x7C),
	Cyan: rgb(0x4D, 0xD0, 0xE1), RedHard: rgb(0xF8, 0x51, 0x49), Green: rgb(0x3F, 0xB9, 0x50), Dark: true}

func workspacePalette(dark bool) wsPalette {
	if dark {
		return darkWorkspace
	}
	return lightWorkspace
}
