# WinUI 公开声明

由 TestPublicReference 从框架源码生成。用法和资源生命周期见 [API 指南](API.md)。

[gfx](#gfx) · [host](#host) · [widget](#widget)

## gfx

### [alpha_text_windows.go](../gfx/alpha_text_windows.go)

~~~go
func (r *Raster) TextAlpha(dst *Surface, font Font, rect Rect, ink Color, text string, align Alignment) bool

func (r *Raster) TextAlphaClipped(dst *Surface, font Font, rect, clip Rect, ink Color, text string, align Alignment) bool

func (r *Raster) TextWrappedAlphaClipped(dst *Surface, font Font, rect, clip Rect, ink Color, text string) bool
~~~

### [contrast_windows.go](../gfx/contrast_windows.go)

~~~go
func ContrastRatio(a, b Color) float64
~~~

### [font_windows.go](../gfx/font_windows.go)

~~~go
const (
	Regular         int32 = 400
	Bold            int32 = 700
	QualitySoft     byte  = 4
	QualitySharp    byte  = 5
	QualityStandard byte  = 6
)

func FontQuality(q byte) byte

type FontSpec struct {
	SizeTenths, LineHeight, Weight int32
}

type FontRole int

const (
	FontEmptyTitle FontRole = iota
	FontModalTitle
	FontNav
	FontNavActive
	FontPanelTitle
	FontBody
	FontBodyBold
	FontSub
	FontGroup
	FontBadge
	FontKeycap
	FontMono
	FontTable
	FontTableMono
)

func RoleSpec(role FontRole) FontSpec

func UIStack() []string

func MonoStack() []string

func InstalledFamilies() map[string]bool

func PickFamily(stack []string) string

func CreateFont(face string, spec FontSpec, dpi int32, quality byte) uintptr

func ReleaseFont(handle uintptr)

func ActualFace(handle uintptr) string

type FontSet struct {
	// contains filtered or unexported fields
}

func NewFontSet(dpi int32, quality byte) *FontSet

func (s *FontSet) Face(face string, spec FontSpec) uintptr

func (s *FontSet) Font(role FontRole) Font

func (s *FontSet) Close()
~~~

### [glyph_windows.go](../gfx/glyph_windows.go)

~~~go
type Glyph uint8

const (
	GlyphPlus Glyph = iota
	GlyphMinimize
	GlyphClose
	GlyphCheck
	GlyphArrowUp
	GlyphArrowDown
	GlyphChevronRight
	GlyphChevronDown
)

func (g Glyph) Strokes(bounds Rect, draw func(from, to Point, width float32))

func (r *Raster) Glyph(dc uintptr, bounds Rect, glyph Glyph, ink Color)
~~~

### [high_contrast_windows.go](../gfx/high_contrast_windows.go)

~~~go
type HighContrastPalette struct {
	Canvas        Color
	Text          Color
	Panel         Color
	Highlight     Color
	HighlightText Color
	ButtonText    Color
	GrayText      Color
	Accent        Color
	Danger        Color
}

func HighContrastTheme(base Theme, p HighContrastPalette) Theme

func HighContrastPaletteFromSystemRGB(window, text, highlight, highlightText, btnFace, btnText, gray uint32) HighContrastPalette
~~~

### [icon_windows.go](../gfx/icon_windows.go)

~~~go
const (
	IconGridSize    = 16
	IconStrokeWidth = 1.5
)

type IconGrid struct {
	Square Rect
	Edge   int32
	// contains filtered or unexported fields
}

func NewIconGrid(r Rect, units float64) IconGrid

func (g IconGrid) X(x float64) int32

func (g IconGrid) Y(y float64) int32

func (g IconGrid) StrokeWidth() float64

type IconID uint32

type IconCache struct {
	OnAllocationFailure func()
	// contains filtered or unexported fields
}

func (c *IconCache) Len() int

func (c *IconCache) Bitmap(id IconID, edge int32, ink Color) uintptr

func (c *IconCache) Close()

func (c *IconCache) Draw(dc uintptr, r Rect, id IconID, ink Color, paint func(uintptr, Rect, Color))
~~~

### [image_windows.go](../gfx/image_windows.go)

~~~go
type Image struct {
	// contains filtered or unexported fields
}

func NewImage(src image.Image) (*Image, error)

func (img *Image) Width() int32

func (img *Image) Height() int32

func (img *Image) Close()

func (img *Image) Draw(dc uintptr, dst Rect) bool
~~~

### [raster_windows.go](../gfx/raster_windows.go)

~~~go
type Raster struct {
	// contains filtered or unexported fields
}

func (r *Raster) Close()

func (r *Raster) WithMask(w, h int32, draw func([]byte)) bool

func Coverage(dist float64) uint8

func RoundedRectDistance(r Rect, x, y float64, radius int32) float64

func (r *Raster) Composite(dc uintptr, at Point, mask []byte, w, h int32, from, to Color)

func (r *Raster) FillAlpha(dc uintptr, rect Rect, color Color, alpha uint8)

func (r *Raster) RoundedAlpha(dc uintptr, rect Rect, radius int32, color Color, alpha uint8)

func (r *Raster) FillArea(dc uintptr, rect Rect, color Color, alphaTop float64, tops []float32)

func (r *Raster) Circle(dc uintptr, center Point, radius int32, color Color, stroke float32)

func (r *Raster) Line(dc uintptr, from, to Point, color Color, width float32)
~~~

### [surface_windows.go](../gfx/surface_windows.go)

~~~go
type Rect = win32.Rect

type Point = win32.Point

type Color = win32.Color

type Surface = win32.Surface

func NewDIB(target uintptr, w, h int32) *Surface

func NewCompatible(target uintptr, w, h int32) *Surface

func Flush()
~~~

### [text_windows.go](../gfx/text_windows.go)

~~~go
type Font struct{ Primary, Fallback uintptr }

type Alignment uintptr

const (
	AlignLeft Alignment = iota
	AlignCenter
	AlignRight
)

func IsCJKRune(r rune) bool

func ContainsCJK(s string) bool

func (f Font) MeasureText(dc uintptr, text string) (width, height int32)

func (f Font) DrawText(dc uintptr, rect Rect, color Color, text string, align Alignment)

func (f Font) WrappedHeight(dc uintptr, text string, width int32) int32

func (f Font) WrappedSize(dc uintptr, text string, width int32) (int32, int32)

func (f Font) DrawWrapped(dc uintptr, rect Rect, color Color, text string)
~~~

### [theme_windows.go](../gfx/theme_windows.go)

~~~go
type Layers struct {
	Backdrop, Subtle, Inset, Elevated       Color
	Border, BorderStrong, Text, Muted, Hint Color
	Info, Positive, Negative                Color
}

type Theme struct {
	WorkspaceSurface, PageCanvas, Canvas, Gutter, SidebarSurface               Color
	Panel, Raised, Bar, Search, TabStripBg, SegmentActive                      Color
	Border, BorderStrong, SoftBorder, PaneDivider, PaneDividerHover            Color
	CardSurface, CardBorder, CardHoverBorder, CardTopHighlight, CardBottomEdge Color
	Text, Muted, Subtle, DisabledText, DisabledBg                              Color
	Accent, AccentHover, AccentPressed, AccentSoft, AccentText, AccentOnFill   Color
	Primary, PrimaryText, Selected, Hover, Pressed, Stripe, NeutralBadge       Color
	Success, Warning, Danger, SuccessBg, WarningBg, DangerBg                   Color
	Layers                                                                     Layers
}

type Accent uint8

const (
	Indigo Accent = iota
	Blue
	Green
)

func DefaultTheme(dark bool) Theme

func NewTheme(dark bool, accent Accent) Theme

func (t Theme) IsDark() bool

func RGB(r, g, b byte) Color

func Mix(a, b Color, t float64) Color
~~~

## host

### [accessibility_semantics_windows.go](../host/accessibility_semantics_windows.go)

~~~go
type AccessibilityRole string

const (
	AccessibilityRoleButton   AccessibilityRole = "button"
	AccessibilityRoleText     AccessibilityRole = "text"
	AccessibilityRoleLabel    AccessibilityRole = "label"
	AccessibilityRoleCheckBox AccessibilityRole = "check-box"
	AccessibilityRoleRadio    AccessibilityRole = "radio-button"
	AccessibilityRoleTab      AccessibilityRole = "tab"
	AccessibilityRoleListItem AccessibilityRole = "list-item"
	AccessibilityRoleStatus   AccessibilityRole = "status"
	AccessibilityRoleGroup    AccessibilityRole = "group"
)

type AccessibilityNode struct {
	ID      WidgetID
	Role    AccessibilityRole
	Name    string
	Enabled bool
	Rect    gfx.Rect
}

type AccessibilityContent struct {
	WindowName string
	Enabled    bool
	Nodes      []AccessibilityNode
}

type AccessibilityView interface {
	AccessibilityContent() AccessibilityContent
}

type AccessibilityNodeSnapshot struct {
	ID         WidgetID
	Role       AccessibilityRole
	Name       string
	Enabled    bool
	Focused    bool
	ScreenRect gfx.Rect
}

type AccessibilitySnapshot struct {
	WindowName string
	Enabled    bool
	Focused    bool
	Nodes      []AccessibilityNodeSnapshot
}

func (w *Window) AccessibilitySnapshot() (AccessibilitySnapshot, bool)
~~~

### [accessibility_tree_windows.go](../host/accessibility_tree_windows.go)

~~~go
const (
	AccessibilityRoleTable      AccessibilityRole = "table"
	AccessibilityRoleRow        AccessibilityRole = "row"
	AccessibilityRoleCell       AccessibilityRole = "cell"
	AccessibilityRoleHeader     AccessibilityRole = "header"
	AccessibilityRoleHeaderItem AccessibilityRole = "header-item"
)

type AccessibilityGridMeta struct {
	RowCount, ColumnCount int
}

type AccessibilityGridItemMeta struct {
	Row, Column         int
	RowSpan, ColumnSpan int
	GridID              WidgetID
}

type AccessibilityTreeNode struct {
	ID            WidgetID
	ParentID      WidgetID
	Role          AccessibilityRole
	Name          string
	Enabled       bool
	Focusable     bool
	Rect          gfx.Rect
	PositionInSet int
	SizeOfSet     int
	Grid          *AccessibilityGridMeta
	GridItem      *AccessibilityGridItemMeta
}

type AccessibilityTreeContent struct {
	Enabled bool
	Nodes   []AccessibilityTreeNode
}

type AccessibilityTreeView interface {
	AccessibilityTree() AccessibilityTreeContent
}
~~~

### [app_windows.go](../host/app_windows.go)

~~~go
type App struct {
	// contains filtered or unexported fields
}

type Backdrop = win32.Backdrop

const (
	BackdropNone    = win32.BackdropNone
	BackdropMica    = win32.BackdropMica
	BackdropAcrylic = win32.BackdropAcrylic

	BackdropBlur = win32.BackdropBlur
)

type Options struct {
	Title               string
	Width, Height       int32
	MinWidth, MinHeight int32
	Theme               gfx.Theme

	Opacity uint8

	Backdrop Backdrop

	BackdropTint uint8

	TopMost bool

	IconICO []byte

	Placement *Placement
}

type View interface {
	Draw(*Frame)
	Activate(*Window, WidgetID, CommandID)
}

type Window struct {
	// contains filtered or unexported fields
}

func Run(start func(*App) error) error

func (a *App) Open(o Options, v View) (*Window, error)

func (w *Window) OpenModal(o Options, v View) (*Window, error)

func OpenOwnedModal(ownerHWND uintptr, o Options, v View, onClose func()) (*Window, error)

func (w *Window) DPI() int32

func (w *Window) Done() <-chan struct{}

func (w *Window) Opacity() uint8

func (w *Window) SetOpacity(alpha uint8) bool

func (w *Window) Backdrop() Backdrop

func (w *Window) EffectiveBackdrop() Backdrop

func (w *Window) SetBackdrop(kind Backdrop) Backdrop

func (w *Window) BackdropTint() uint8

func (w *Window) SetBackdropTint(alpha uint8)

func (w *Window) SetTitle(title string) bool

func (w *Window) SetTheme(t gfx.Theme)

func (w *Window) Invalidate()

func (w *Window) Close()

func (w *Window) Post(fn func()) bool
~~~

### [checks_windows.go](../host/checks_windows.go)

~~~go
func RunChecks(timeout time.Duration, run func() int) int

func RunClipboardChecks(timeout time.Duration, run func() int) int

func CheckDesktop(nativeClipboard bool) error
~~~

### [child_windows.go](../host/child_windows.go)

~~~go
type WheelView interface {
	Wheel(point gfx.Point, delta int)
}

type NativeChild struct {
	Create func(parent uintptr) (uintptr, error)
	Layout func(hwnd uintptr, dpi int32, theme gfx.Theme)
}

type Edit struct {
	Value       string
	Placeholder string
	Submit      CommandID
	Cancel      CommandID
	Tab         CommandID
	Navigate    bool
	Monospace   bool
	Multiline   bool
	ReadOnly    bool
	Password    bool
	// contains filtered or unexported fields
}

func (e *Edit) RequestFocus()

func (f *Frame) FocusedEditID() WidgetID

func (f *Frame) MountChild(id WidgetID, n *NativeChild, box, viewport gfx.Rect) (State, error)

func (f *Frame) Edit(id WidgetID, e *Edit, box, viewport gfx.Rect) (State, error)
~~~

### [clipboard_windows.go](../host/clipboard_windows.go)

~~~go
var (
	ErrClipboardBusy    = errors.New("winui: clipboard is busy")
	ErrClipboardTimeout = errors.New("winui: clipboard response timed out, result unknown")
)

func (w *Window) CopyText(text string, done func(error)) error

func (w *Window) ReadText(done func(string, error)) error
~~~

### [feedback_windows.go](../host/feedback_windows.go)

~~~go
type FileFilter struct {
	Name, Pattern string
}

type FileDialog struct {
	Title, Directory, Name string
	DefaultExt             string
	Filters                []FileFilter
	Save                   bool
	NoOverwritePrompt      bool
}

func (w *Window) ChooseFile(o FileDialog) (string, bool, error)

func (w *Window) ChooseFiles(o FileDialog) ([]string, bool, error)

func ChooseFileForOwner(owner uintptr, o FileDialog) (string, bool, error)

func ChooseFilesForOwner(owner uintptr, o FileDialog) ([]string, bool, error)

func ChooseFolderForOwner(owner uintptr, title string) (string, bool, error)

func (w *Window) ChooseFolder(title string) (string, bool, error)

type ContextView interface {
	Context(*Window, WidgetID, CommandID, gfx.Point)
}

func (f *Frame) CanNotify() bool

func (f *Frame) Notice(b gfx.Rect)

func (f *Frame) WakeAt(at time.Time)
~~~

### [focus_windows.go](../host/focus_windows.go)

~~~go
type FocusDirection uint8

const (
	FocusNext FocusDirection = iota + 1
	FocusPrevious
	FocusLeft
	FocusRight
	FocusUp
	FocusDown
)

func (w *Window) MoveFocus(dir FocusDirection) bool

type SessionEvent uint32

const (
	SessionEventConsoleConnect    SessionEvent = 1
	SessionEventConsoleDisconnect SessionEvent = 2
	SessionEventRemoteConnect     SessionEvent = 3
	SessionEventRemoteDisconnect  SessionEvent = 4
	SessionEventLock              SessionEvent = 7
	SessionEventUnlock            SessionEvent = 8
)

func (w *Window) HandleSessionEvent(ev SessionEvent) bool

func (w *Window) SessionSuspended() bool
~~~

### [frame_windows.go](../host/frame_windows.go)

~~~go
type WidgetID uint64

type CommandID uint32

func HashID(scope WidgetID, key uint64) WidgetID

type Frame struct {
	DC      uintptr
	Bounds  gfx.Rect
	DPI     int32
	Theme   gfx.Theme
	Fonts   *gfx.FontSet
	Raster  *gfx.Raster
	Icons   *gfx.IconCache
	Pointer gfx.Point
	Inside  bool
	// contains filtered or unexported fields
}

func (f *Frame) Px(n int32) int32

func (f *Frame) Fill(r gfx.Rect, c gfx.Color)

func (f *Frame) Backdrop() Backdrop

func (f *Frame) ClipBounds() gfx.Rect

func (f *Frame) WithClip(r gfx.Rect, paint func())

func (f *Frame) Cursor(r gfx.Rect, c Cursor)

func (f *Frame) FillAlpha(r gfx.Rect, c gfx.Color, alpha uint8)

func (f *Frame) Text(r gfx.Rect, role gfx.FontRole, ink gfx.Color, s string, a gfx.Alignment)

func (f *Frame) TextWrapped(r gfx.Rect, role gfx.FontRole, ink gfx.Color, s string)

func (f *Frame) Image(r gfx.Rect, img *gfx.Image)

func (f *Frame) ID(key uint64) WidgetID

func (f *Frame) PushID(key uint64)

func (f *Frame) PopID()

func (f *Frame) Hit(id WidgetID, cmd CommandID, r gfx.Rect) State
~~~

### [high_contrast_windows.go](../host/high_contrast_windows.go)

~~~go
type HighContrastQueryFunc func() (palette gfx.HighContrastPalette, enabled bool, ok bool)

type HighContrastStatus struct {
	Tracking    bool
	Enabled     bool
	QueryFailed bool
}

func (w *Window) EnableHighContrast(fallback gfx.Theme)

func (w *Window) DisableHighContrast()

func (w *Window) SetHighContrastQueryFunc(fn HighContrastQueryFunc)

func (w *Window) HighContrastStatus() HighContrastStatus

func (w *Window) RefreshHighContrast() HighContrastStatus
~~~

### [ime_geometry_windows.go](../host/ime_geometry_windows.go)

~~~go
func (w *Window) IMECandidateBounds(width, height int32) IMECandidatePlacement

type PhysicalPoint struct {
	X, Y int64
}

type PhysicalRect struct {
	Left, Top, Right, Bottom int64
}

type IMECandidatePlacementKind uint8

const (
	IMECandidateBelow IMECandidatePlacementKind = iota + 1
	IMECandidateAbove
)

type IMECandidateGeometryInput struct {
	Caret        PhysicalRect
	Clip         PhysicalRect
	ScreenOrigin PhysicalPoint
	WorkArea     PhysicalRect

	CandidateWidth  int64
	CandidateHeight int64
}

type IMECandidatePlacement struct {
	X, Y      int64
	Width     int64
	Height    int64
	Kind      IMECandidatePlacementKind
	Available bool
}

func ComputeIMECandidatePlacement(in IMECandidateGeometryInput) IMECandidatePlacement
~~~

### [input_windows.go](../host/input_windows.go)

~~~go
type State struct{ Hovered, Pressed, Focused bool }

type Activation struct {
	Point                        gfx.Point
	Pointer, Double, Ctrl, Shift bool
}

func (w *Window) Activation() Activation

type KeyDownView interface {
	KeyDown(*Window, uint32) bool
}

type KeyEvent struct {
	Key                      uint32
	Ctrl, Shift, Alt, Repeat bool
}

type KeyView interface {
	Key(*Window, KeyEvent) bool
}

type CopyView interface {
	Copy(*Window, WidgetID, CommandID)
}

type CloseView interface {
	CanClose(*Window) bool
}

type DropView interface {
	Drop(*Window, []string, gfx.Point)
}

type Cursor = win32.Cursor

const (
	CursorArrow  Cursor = win32.CursorArrow
	CursorHand   Cursor = win32.CursorHand
	CursorIBeam  Cursor = win32.CursorIBeam
	CursorSizeWE Cursor = win32.CursorSizeWE
	CursorSizeNS Cursor = win32.CursorSizeNS
)

type DragView interface {
	Drag(WidgetID, CommandID, gfx.Point, bool) bool
}

type DragPressView interface {
	DragPress(*Window, WidgetID, CommandID, gfx.Point, bool) bool
}

type HoverDamageView interface {
	HoverDamage(from, to gfx.Point) (gfx.Rect, bool)
}

type PressInfo struct {
	Widget  WidgetID
	Command CommandID
	Point   gfx.Point
	Pointer bool
	Double  bool
	Ctrl    bool
	Shift   bool
}

func (w *Window) PressInfo() PressInfo

func (w *Window) DragOwner() (WidgetID, CommandID, bool)

func (f *Frame) PressInfo() PressInfo

func (f *Frame) DragOwner() (WidgetID, CommandID, bool)
~~~

### [overlay_windows.go](../host/overlay_windows.go)

~~~go
type Overlay interface {
	DrawOverlay(f *Frame, anchor gfx.Rect) gfx.Rect
}

type OverlayFocus interface {
	InitialCommand() CommandID
}

type OverlayNavigator interface {
	Navigate(current CommandID, direction int) CommandID
}

func (w *Window) OpenOverlay(id WidgetID, view Overlay) bool

func (w *Window) CloseOverlay()
~~~

### [placement_geometry_windows.go](../host/placement_geometry_windows.go)

~~~go
func ResolveWindowStatePlacement(st WindowState, monitors []MonitorArea, minWidthPx, minHeightPx int32) (Placement, bool)

func RecheckWindowPlacement(current Placement, monitors []MonitorArea, minWidthPx, minHeightPx int32) (Placement, bool)
~~~

### [placement_state_windows.go](../host/placement_state_windows.go)

~~~go
const WindowStateVersion = 1

type MonitorArea struct {
	Bounds     gfx.Rect `json:"bounds"`
	WorkArea   gfx.Rect `json:"workArea"`
	DPI        int32    `json:"dpi"`
	DeviceName string   `json:"deviceName,omitempty"`
	Primary    bool     `json:"primary,omitempty"`
}

type WindowState struct {
	Version     int       `json:"version"`
	Key         string    `json:"key"`
	Normal      Placement `json:"normal"`
	RefWorkArea gfx.Rect  `json:"refWorkArea"`
	DPI         int32     `json:"dpi"`
	Maximized   bool      `json:"maximized"`
	MonitorID   string    `json:"monitorId,omitempty"`
}

func (s WindowState) Validate() error

func (s WindowState) RestorePlacement(minWidthPx, minHeightPx int32) (Placement, bool)

func (w *Window) CaptureWindowState(key string) (WindowState, bool)

func (w *Window) RecheckPlacement(minWidthPx, minHeightPx int32) bool
~~~

### [shortcut_windows.go](../host/shortcut_windows.go)

~~~go
type ShortcutScope string

const (
	ShortcutScopeWindow  ShortcutScope = "window"
	ShortcutScopeOverlay ShortcutScope = "overlay"
	ShortcutScopeModal   ShortcutScope = "modal"
)

type ShortcutCombo struct {
	Key              uint32
	Ctrl, Shift, Alt bool
}

func ShortcutLetter(letter rune) uint32

func (c ShortcutCombo) Valid() bool

func (c ShortcutCombo) String() string

type ShortcutBinding struct {
	Scope   ShortcutScope
	Combo   ShortcutCombo
	Label   string
	Target  WidgetID
	Command CommandID
}

type ShortcutConflictError struct {
	Scope                   ShortcutScope
	Combo                   ShortcutCombo
	ExistingLabel, NewLabel string
}

func (e *ShortcutConflictError) Error() string

type ShortcutTable struct {
	// contains filtered or unexported fields
}

func (t *ShortcutTable) Register(b ShortcutBinding) error

func (t *ShortcutTable) Unregister(scope ShortcutScope, c ShortcutCombo)

func (t *ShortcutTable) ClearScope(scope ShortcutScope)

func (t *ShortcutTable) Lookup(scope ShortcutScope, c ShortcutCombo) (ShortcutBinding, bool)

func (t *ShortcutTable) Bindings(scope ShortcutScope) []ShortcutBinding

func (w *Window) ActiveShortcutScope() ShortcutScope

func (w *Window) RegisterShortcut(b ShortcutBinding) error

func (w *Window) UnregisterShortcut(scope ShortcutScope, c ShortcutCombo)

func (w *Window) ClearShortcuts(scope ShortcutScope)

func (w *Window) DispatchShortcut(c ShortcutCombo) bool
~~~

### [snapshot_windows.go](../host/snapshot_windows.go)

~~~go
func (w *Window) Snapshot() *image.RGBA
~~~

### [tray_windows.go](../host/tray_windows.go)

~~~go
type TrayEvent uint8

const (
	TrayClick TrayEvent = iota + 1
	TrayDoubleClick
	TrayContextMenu
)

type TrayOptions struct {
	Tooltip string
	IconICO []byte
	OnEvent func(w *Window, ev TrayEvent)
}

type Tray struct {
	// contains filtered or unexported fields
}

func (w *Window) NewTray(o TrayOptions) (*Tray, error)

func (t *Tray) SetTooltip(s string) error

func (t *Tray) SetIconICO(data []byte) error

func (t *Tray) Notify(title, body string) error

func (t *Tray) Close()
~~~

### [window_extra_windows.go](../host/window_extra_windows.go)

~~~go
type Placement struct {
	Left, Top, Width, Height int32
	Maximized                bool
}

func (w *Window) Placement() Placement

func (w *Window) SetTopMost(top bool)

func (w *Window) TopMost() bool

func (w *Window) Hide()

func (w *Window) Show()

func (w *Window) SetIconICO(data []byte) error
~~~

## widget

### [accessibility_table_windows.go](../widget/accessibility_table_windows.go)

~~~go
type TableAccessibilityLabels struct {
	RowName    func(viewRow int, rowKey uint64) string
	CellName   func(viewRow int, colPos int, rowKey, colKey uint64) string
	HeaderName func(col Column) string
}

func (t *Table) AccessibilityTreeNodes(tableID, parentID host.WidgetID, name string, enabled bool, cols []Column, total int, labels TableAccessibilityLabels) []host.AccessibilityTreeNode
~~~

### [accessibility_visual_windows.go](../widget/accessibility_visual_windows.go)

~~~go
func HighContrastFocusFrame(f *host.Frame, r gfx.Rect, focused, selected, hasError bool)
~~~

### [accordion_windows.go](../widget/accordion_windows.go)

~~~go
type Section struct {
	Command  host.CommandID
	Title    string
	Summary  string
	Expanded bool
}

func SectionHeader(f *host.Frame, id host.WidgetID, s Section, r gfx.Rect) host.State
~~~

### [arrange_windows.go](../widget/arrange_windows.go)

~~~go
type Padding struct {
	Left, Top, Right, Bottom int32
}

type StackVAlign uint8

const (
	StackTop StackVAlign = iota
	StackMiddle
	StackBottom
)

type CellSpec struct {
	Min, Max   int32
	Grow       uint16
	Align      gfx.Alignment
	VAlign     StackVAlign
	MinY, MaxY int32
	GrowY      uint16
}

type Arranger struct {
	// contains filtered or unexported fields
}

func (a *Arranger) Row(f *host.Frame, b gfx.Rect, dst []gfx.Rect, pad Padding, gap int32, cells []CellSpec) []gfx.Rect

func (a *Arranger) Column(f *host.Frame, b gfx.Rect, dst []gfx.Rect, pad Padding, gap int32, cells []CellSpec) []gfx.Rect

func (a *Arranger) Grid(f *host.Frame, b gfx.Rect, dst []gfx.Rect, pad Padding, rowGap, colGap int32, rows, cols []CellSpec) []gfx.Rect

func (a *Arranger) Stack(f *host.Frame, b gfx.Rect, dst []gfx.Rect, pad Padding, cells []CellSpec) []gfx.Rect

func (a *Arranger) SplitPane(f *host.Frame, s *Split, id host.WidgetID, cmd host.CommandID, b gfx.Rect, pad Padding, axis Axis) (gfx.Rect, gfx.Rect)
~~~

### [bars_windows.go](../widget/bars_windows.go)

~~~go
type PageTab struct {
	Command, Close host.CommandID
	Label          string
}

type TabBar struct {
	Pages  []PageTab
	Active host.CommandID
	// contains filtered or unexported fields
}

func (b *TabBar) Handle(cmd host.CommandID) bool

func (b *TabBar) Draw(f *host.Frame, id host.WidgetID, r gfx.Rect, previous, next host.CommandID)

type Tool struct {
	Command host.CommandID
	Label   string
	Width   int32
	Style   Style
}

type Toolbar struct {
	// contains filtered or unexported fields
}

func (b *Toolbar) Draw(f *host.Frame, id host.WidgetID, r gfx.Rect, more host.CommandID, items []Tool)

func (b *Toolbar) OpenMore(w *host.Window) bool
~~~

### [breadcrumb_windows.go](../widget/breadcrumb_windows.go)

~~~go
type Crumb struct {
	Command host.CommandID
	Label   string
}

type Breadcrumb struct {
	// contains filtered or unexported fields
}

func (b *Breadcrumb) OpenMore(w *host.Window) bool

func (b *Breadcrumb) Draw(f *host.Frame, id host.WidgetID, r gfx.Rect, crumbs []Crumb, moreCmd host.CommandID)
~~~

### [cardgrid_windows.go](../widget/cardgrid_windows.go)

~~~go
type CardGrid struct {
	MinCardWidth int32
	CardHeight   int32
	Gap          int32
	Offset       int32
	// contains filtered or unexported fields
}

func (c *CardGrid) Cols() int

func (c *CardGrid) VisibleRange(total int) (int, int)

func (c *CardGrid) Wheel(pt gfx.Point, delta int) bool

func (c *CardGrid) Drag(y int32, start bool) bool

func (c *CardGrid) EnsureVisible(index int)

func (c *CardGrid) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, total int, drawCard func(index int, cardRect gfx.Rect))
~~~

### [charts_windows.go](../widget/charts_windows.go)

~~~go
type BarItem struct {
	Label string
	Value float64
	Tone  Tone
}

type BarChart struct {
	Items      []BarItem
	Horizontal bool
	Max        float64
}

func (b *BarChart) Draw(f *host.Frame, r gfx.Rect)

func GaugeRing(f *host.Frame, r gfx.Rect, fraction float64, centerLabel, subLabel string, tone Tone)
~~~

### [containers_windows.go](../widget/containers_windows.go)

~~~go
type StepState uint8

const (
	StepPending StepState = iota
	StepActive
	StepDone
	StepError
)

type Step struct {
	Title, Subtitle string
	State           StepState
	Command         host.CommandID
}

type Stepper struct {
	Steps []Step
}

func (s *Stepper) Draw(f *host.Frame, id host.WidgetID, r gfx.Rect)

func Card(f *host.Frame, r gfx.Rect, title, subtitle string, headerAction func(slot gfx.Rect)) gfx.Rect
~~~

### [controls_windows.go](../widget/controls_windows.go)

~~~go
func Panel(f *host.Frame, r gfx.Rect, radius int32, edge, fill gfx.Color)

func PanelAlpha(f *host.Frame, r gfx.Rect, radius int32, edge, fill gfx.Color, alpha uint8)

type Style uint8

const (
	Selected Style = 1 << iota
	Primary
	Disabled
	Dropdown
	Loading
)

func Button(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, label string, style Style) host.State

type Tab struct {
	Command host.CommandID
	Label   string
}

func Tabs(f *host.Frame, group host.WidgetID, r gfx.Rect, tabs []Tab, active host.CommandID)

func TextField(f *host.Frame, id host.WidgetID, e *host.Edit, r gfx.Rect) (host.State, error)

func Link(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, label string, disabled bool) host.State

func ButtonGroup(f *host.Frame, group host.WidgetID, r gfx.Rect, items []Tab, active host.CommandID)
~~~

### [data_cell_edit_windows.go](../widget/data_cell_edit_windows.go)

~~~go
type CellTarget struct {
	Row, Column uint64
}

var ErrCellEditTarget = errors.New("winui: cell edit target is no longer available")

type CellEditor struct {
	Edit     host.Edit
	Editable func(row, column uint64) bool
	Apply    func(target CellTarget, text string) error
	Submit   host.CommandID
	Cancel   host.CommandID
	Tab      host.CommandID
	// contains filtered or unexported fields
}

func (t *Table) BeginEdit(src TableRows, total int, cols []Column, rowKey, colKey uint64) bool

func (t *Table) BeginEditSelection(src TableRows, total int, cols []Column) bool

func (t *Table) SubmitEdit(src TableRows, total int, cols []Column) bool

func (t *Table) TabEdit(w *host.Window, src TableRows, total int, cols []Column, back bool) bool

func (t *Table) CancelEdit() bool

func (t *Table) Editing() bool

func (t *Table) EditTarget() (row, column uint64)

func (t *Table) EditToken() uint64

func (t *Table) EditError() error
~~~

### [data_cell_export_windows.go](../widget/data_cell_export_windows.go)

~~~go
type ExportProgress struct {
	Rows, Total int
	Bytes       int64
}

var ErrCellExportClosed = errors.New("winui: cell export window closed")

var ErrNoCellSelection = errors.New("winui: no cell selection to export")

func (s *CellSelection) Write(w io.Writer, src TableRows, total int, cols []Column, format ExportFormat, header bool) error

func (s *CellSelection) Export(ctx context.Context, w io.Writer, src TableRows, total int,
	cols []Column, format ExportFormat, header bool, progress func(ExportProgress)) error

type CellExport struct {
	// contains filtered or unexported fields
}

type CellExportOptions struct {
	Format   ExportFormat
	Header   bool
	Path     string
	Writer   io.Writer
	Progress func(ExportProgress)
	Done     func(CellExportResult)
}

type CellExportResult struct {
	Rows     int
	Total    int
	Bytes    int64
	Err      error
	Canceled bool
	Path     string
}

func (e *CellExport) Running() bool

func (e *CellExport) Cancel()

func (e *CellExport) Start(w *host.Window, sel *CellSelection, src TableRows, total int,
	cols []Column, opts CellExportOptions) error
~~~

### [data_cell_nav_windows.go](../widget/data_cell_nav_windows.go)

~~~go
func (t *Table) SelectAllCells(src TableRows, total int, cols []Column) bool

func (t *Table) RevalidateCells(src TableRows, total int, cols []Column) bool

func (t *Table) Key(src TableRows, total int, cols []Column, ev host.KeyEvent) bool

func (t *Table) DragCellsWithPress(src TableRows, total int, pt gfx.Point, start bool, press host.PressInfo) bool
~~~

### [data_cells_windows.go](../widget/data_cells_windows.go)

~~~go
type ExportFormat uint8

const (
	ExportTSV ExportFormat = iota

	ExportCSV
)

type CellSelection struct {
	// contains filtered or unexported fields
}

func (s *CellSelection) Clear()

func (s *CellSelection) Active() bool

func (s *CellSelection) Anchor() (row, column uint64)

func (s *CellSelection) Endpoint() (row, column uint64)

func (s *CellSelection) Size(cols []Column) (rows, columns int)

func (s *CellSelection) Revalidate(src TableRows, total int, cols []Column) bool

func (t *Table) SelectCellAt(src TableRows, total int, pt gfx.Point, shift bool) bool

func (t *Table) DragCells(src TableRows, total int, pt gfx.Point, start bool) bool
~~~

### [data_columns_windows.go](../widget/data_columns_windows.go)

~~~go
type ColumnState struct {
	Key    uint64
	Width  int32
	Hidden bool
}

func SaveColumns(cols []Column) []ColumnState

func RestoreColumns(cols []Column, states []ColumnState) bool

func MoveColumn(cols []Column, key uint64, to int) bool

func (t *Table) Reorder(cols []Column, id host.WidgetID, x int32, start bool) bool
~~~

### [data_selection_windows.go](../widget/data_selection_windows.go)

~~~go
type RowSelection struct {
	// contains filtered or unexported fields
}

func (s *RowSelection) Clear()

func (s *RowSelection) Count() int

func (s *RowSelection) Contains(key uint64) bool

func (t *Table) SelectRow(id host.WidgetID, src TableRows, total int, ctrl, shift bool) bool

func (t *Table) TSV(src TableRows, total int, cols []Column, header bool) string
~~~

### [data_view_windows.go](../widget/data_view_windows.go)

~~~go
type TableView struct {
	// contains filtered or unexported fields
}

func (v *TableView) Reset(src TableRows, total int, keep func(index int) bool, compare func(a, b int) int)

func (v *TableView) Page(offset, limit int)

func (v *TableView) Count() int

func (v *TableView) Len() int

func (v *TableView) SourceIndex(index int) int

func (v *TableView) RowKey(index int) uint64

func (v *TableView) CellText(index int, column uint64) string
~~~

### [data_windows.go](../widget/data_windows.go)

~~~go
func ListRange(total, offset int, height, rowHeight int32) (first, end int)

type TableRows interface {
	RowKey(index int) uint64
	CellText(index int, column uint64) string
}

type Column struct {
	Key             uint64
	Label           string
	Width, MinWidth int32
	Align           gfx.Alignment
	Muted           bool
	Sort            int
	Hidden          bool
}

type TableCell struct {
	Row, Column uint64
	Index       int
	Rect        gfx.Rect
	Selected    bool
}

type Table struct {
	Offset, Visible     int
	Selected            uint64
	Selection           *RowSelection
	CellSelection       *CellSelection
	Horizontal          bool
	Frozen              int
	ScrollX, MaxScrollX int32
	PaintCell           func(*host.Frame, TableCell) bool
	Editor              *CellEditor
	// contains filtered or unexported fields
}

func (t *Table) Row(id host.WidgetID) uint64

func (t *Table) CellAt(pt gfx.Point) (row, column uint64)

func (t *Table) CellRect(row, column uint64) (gfx.Rect, bool)

func (t *Table) Header(id host.WidgetID) uint64

func (t *Table) Resize(cols []Column, id host.WidgetID, x int32, start bool) bool

func (t *Table) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, b gfx.Rect, cols []Column, total int, src TableRows)
~~~

### [daterange_windows.go](../widget/daterange_windows.go)

~~~go
type DateRange struct {
	Start, End time.Time
}

func OpenDateRangePicker(owner *host.Window, initial DateRange, choose func(DateRange)) (*host.Window, error)

func DateRangeField(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, v DateRange, placeholder string, disabled bool) host.State
~~~

### [dialogs_windows.go](../widget/dialogs_windows.go)

~~~go
func OpenMessage(owner *host.Window, title, text string, buttons []string, choose func(int)) (*host.Window, error)

func OpenDatePicker(owner *host.Window, initial time.Time, clock bool, choose func(time.Time)) (*host.Window, error)
~~~

### [diffview_windows.go](../widget/diffview_windows.go)

~~~go
type DiffOp uint8

const (
	DiffEqual DiffOp = iota
	DiffInsert
	DiffDelete
	DiffModify
)

type DiffLine struct {
	Op        DiffOp
	LeftNo    int
	RightNo   int
	LeftText  string
	RightText string
}

type DiffMode uint8

const (
	DiffSideBySide DiffMode = iota
	DiffUnified
)

func ComputeDiff(left, right string) []DiffLine

type DiffView struct {
	Lines   []DiffLine
	Mode    DiffMode
	Offset  int
	OffsetX int32
	Anchor  int
	Active  int
	// contains filtered or unexported fields
}

func (v *DiffView) HunkCount() int

func (v *DiffView) NextHunk() bool

func (v *DiffView) PrevHunk() bool

func (v *DiffView) Reset(lines []DiffLine)

func (v *DiffView) SetSelection(anchor, active int)

func (v *DiffView) Click(id host.WidgetID, shift bool) bool

func (v *DiffView) SelectedText() string

func (v *DiffView) Wheel(pt gfx.Point, delta int) bool

func (v *DiffView) IsScrollBar(id host.WidgetID) bool

func (v *DiffView) Drag(y int32, start bool) bool

func (v *DiffView) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, b gfx.Rect)
~~~

### [drawer_windows.go](../widget/drawer_windows.go)

~~~go
type Drawer struct {
	Open  bool
	Title string
	Width int32

	ContentHeight int32
	// contains filtered or unexported fields
}

func (d *Drawer) ScrollCommand(id host.WidgetID) host.CommandID

func (d *Drawer) Wheel(pt gfx.Point, delta int) bool

func (d *Drawer) Drag(y int32, start bool) bool

func (d *Drawer) HandleKey(ev host.KeyEvent) bool

func (d *Drawer) Draw(f *host.Frame, id host.WidgetID, closeCmd host.CommandID, bounds gfx.Rect, body func(f *host.Frame, content, viewport gfx.Rect))
~~~

### [feedback_windows.go](../widget/feedback_windows.go)

~~~go
type Feedback struct {
	// contains filtered or unexported fields
}

func (b *Feedback) Tooltip(f *host.Frame, id host.WidgetID, r gfx.Rect, text string)

func (b *Feedback) Toast(w *host.Window, text string, danger bool)

func (b *Feedback) Draw(f *host.Frame)
~~~

### [fields_windows.go](../widget/fields_windows.go)

~~~go
type Field struct {
	Edit     *host.Edit
	Required bool
	Validate func(string) error
	Err      error
}

func ValidateForm(fields []Field) bool

func NumberRange(min, max float64) func(string) error

type NumberEdit struct {
	Edit           host.Edit
	Min, Max, Step int64
}

func (n *NumberEdit) Validate(value string) error

func (n *NumberEdit) Adjust(increase bool) bool

func (n *NumberEdit) Draw(f *host.Frame, id host.WidgetID, dec, inc host.CommandID, b gfx.Rect) error

type ComboBox struct {
	Query host.Edit
	// contains filtered or unexported fields
}

func (b *ComboBox) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, box, viewport gfx.Rect) error

func (b *ComboBox) Open(w *host.Window, items []MenuItem) bool

func (b *ComboBox) Choose(items []MenuItem, cmd host.CommandID) bool
~~~

### [form_windows.go](../widget/form_windows.go)

~~~go
func CheckBox(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, label string, checked, disabled bool) host.State

func Radio(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, label string, checked, disabled bool) host.State

func Switch(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, label string, checked, disabled bool) host.State

func Progress(f *host.Frame, r gfx.Rect, fraction float64)

func Select(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, items []MenuItem, placeholder string, disabled bool) host.State
~~~

### [inputs_windows.go](../widget/inputs_windows.go)

~~~go
type SearchBox struct {
	Edit  host.Edit
	Delay time.Duration
	// contains filtered or unexported fields
}

func (s *SearchBox) Draw(f *host.Frame, id host.WidgetID, clearCmd host.CommandID, r, viewport gfx.Rect) (changed bool, err error)

func (s *SearchBox) Flush() (string, bool)

func (s *SearchBox) Clear() bool

type PathField struct {
	Edit        host.Edit
	ButtonLabel string
	Folder      bool
	Dialog      host.FileDialog
}

func (p *PathField) Draw(f *host.Frame, id host.WidgetID, browseCmd host.CommandID, r, viewport gfx.Rect) error

func (p *PathField) Browse(w *host.Window) (string, bool, error)

func (p *PathField) AcceptDrop(paths []string) bool
~~~

### [kv_windows.go](../widget/kv_windows.go)

~~~go
type KeyValueRow struct {
	ID      uint64
	Enabled bool
	Key     host.Edit
	Value   host.Edit
}

type KeyValueEditor struct {
	Rows []KeyValueRow
	// contains filtered or unexported fields
}

func (e *KeyValueEditor) Height(f *host.Frame) int32

func (e *KeyValueEditor) Add() uint64

func (e *KeyValueEditor) Toggle(id uint64) bool

func (e *KeyValueEditor) Remove(id uint64) bool

func (e *KeyValueEditor) Delete(id uint64) bool

func (e *KeyValueEditor) Row(id host.WidgetID) uint64

func (e *KeyValueEditor) Draw(f *host.Frame, id host.WidgetID, addCmd, toggleCmd, deleteCmd host.CommandID, r, viewport gfx.Rect) error
~~~

### [layout_windows.go](../widget/layout_windows.go)

~~~go
type Axis uint8

const (
	Horizontal Axis = iota
	Vertical
)

type Track struct {
	Min  int32
	Grow uint16
}

func Layout(dst []gfx.Rect, f *host.Frame, b gfx.Rect, axis Axis, gap int32, tracks ...Track) []gfx.Rect

type Split struct {
	Fraction            float64
	MinFirst, MinSecond int32
	// contains filtered or unexported fields
}

func (s *Split) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, b gfx.Rect, a Axis) (gfx.Rect, gfx.Rect)

func (s *Split) Drag(p gfx.Point, start bool) bool
~~~

### [loading_windows.go](../widget/loading_windows.go)

~~~go
func Spinner(f *host.Frame, r gfx.Rect, color gfx.Color)

func IndeterminateProgress(f *host.Frame, r gfx.Rect)

func SkeletonRect(f *host.Frame, r gfx.Rect, radius int32)

func SkeletonLines(f *host.Frame, r gfx.Rect, lines int)
~~~

### [log_buffer_windows.go](../widget/log_buffer_windows.go)

~~~go
type BoundedLogConfig struct {
	MaxLines int

	MaxBytes int64

	MaxLineBytes int
}

type BoundedLogStats struct {
	Lines          int
	Bytes          int64
	PendingBytes   int
	EvictedLines   uint64
	EvictedBytes   uint64
	DroppedBytes   uint64
	TruncatedLines uint64
	Generation     uint64
	Revision       uint64
	BaseLineID     uint64
	MaxLines       int
	MaxBytes       int64
	MaxLineBytes   int
}

type BoundedLogSource struct {
	// contains filtered or unexported fields
}

func NewBoundedLogSource(cfg BoundedLogConfig) *BoundedLogSource

func (b *BoundedLogSource) AppendLine(line string)

func (b *BoundedLogSource) AppendChunk(data []byte)

func (b *BoundedLogSource) Flush()

func (b *BoundedLogSource) Reset()

func (b *BoundedLogSource) Len() int

func (b *BoundedLogSource) At(index int) LogEntry

func (b *BoundedLogSource) LineID(index int) uint64

func (b *BoundedLogSource) BaseLineID() uint64

func (b *BoundedLogSource) IndexOfLineID(id uint64) (int, bool)

func (b *BoundedLogSource) Generation() uint64

func (b *BoundedLogSource) Revision() uint64

func (b *BoundedLogSource) LineTruncated(index int) bool

func (b *BoundedLogSource) Stats() BoundedLogStats

func (b *BoundedLogSource) SnapshotBatch(start, maxCount int) (texts []string, ids []uint64, gen uint64)
~~~

### [logview_windows.go](../widget/logview_windows.go)

~~~go
type LogLevel uint8

const (
	LogInfo LogLevel = iota
	LogDebug
	LogWarn
	LogError
)

type LogEntry struct {
	Time  string
	Level LogLevel
	Text  string
}

type LogSource interface {
	Len() int
	At(index int) LogEntry
}

type LogView struct {
	Follow     bool
	ShowLineNo bool
	Highlight  string
	Offset     int
	OffsetX    int32
	Anchor     int
	Active     int
	// contains filtered or unexported fields
}

func (v *LogView) ScrollToBottom()

func (v *LogView) SetSelection(anchor, active int)

func (v *LogView) Click(id host.WidgetID, shift bool) bool

func (v *LogView) SelectedText(src LogSource) string

func (v *LogView) Wheel(pt gfx.Point, delta int) bool

func (v *LogView) IsScrollBar(id host.WidgetID) bool

func (v *LogView) Drag(y int32, start bool) bool

func (v *LogView) Key(ev host.KeyEvent) bool

func (v *LogView) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, b gfx.Rect, src LogSource)
~~~

### [menu_windows.go](../widget/menu_windows.go)

~~~go
type MenuItem struct {
	Command           host.CommandID
	Label             string
	Checked, Disabled bool
}

func OpenMenu(w *host.Window, anchor host.WidgetID, items []MenuItem) bool

func OpenContextMenu(w *host.Window, anchor host.WidgetID, at gfx.Point, items []MenuItem) bool
~~~

### [page_loader_windows.go](../widget/page_loader_windows.go)

~~~go
type PageLoader struct {
	// contains filtered or unexported fields
}

func (p *PageLoader) Loading() bool

func (p *PageLoader) Cancel()

func (p *PageLoader) Load(w *host.Window, offset, limit int,
	fetch func(context.Context, int, int) (TableRows, int, error),
	apply func(TableRows, int, error)) bool
~~~

### [pager_windows.go](../widget/pager_windows.go)

~~~go
type Pager struct {
	Page     int
	PageSize int
	Total    int
	Loading  bool
}

func (p *Pager) TotalPages() int

func (p *Pager) Clamp()

func (p *Pager) Offset() int

func (p *Pager) Handle(cmd, prevCmd, nextCmd host.CommandID) bool

func (p *Pager) Draw(f *host.Frame, id host.WidgetID, prevCmd, nextCmd host.CommandID, r gfx.Rect)
~~~

### [palette_windows.go](../widget/palette_windows.go)

~~~go
type CommandItem struct {
	Command  host.CommandID
	Title    string
	Category string
	Shortcut string
}

type CommandPalette struct {
	Open   bool
	Search host.Edit
	// contains filtered or unexported fields
}

func (p *CommandPalette) ScrollCommand(id host.WidgetID) host.CommandID

func (p *CommandPalette) Wheel(pt gfx.Point, delta int) bool

func (p *CommandPalette) Drag(y int32, start bool) bool

func (p *CommandPalette) Show()

func (p *CommandPalette) Close()

func (p *CommandPalette) SelectedItem() (CommandItem, bool)

func (p *CommandPalette) Submit() (CommandItem, bool)

func (p *CommandPalette) Move(delta int) bool

func (p *CommandPalette) HandleKey(ev host.KeyEvent) (host.CommandID, bool)

func (p *CommandPalette) Draw(f *host.Frame, id host.WidgetID, submitCmd, cancelCmd host.CommandID, r gfx.Rect, items []CommandItem)
~~~

### [plot_windows.go](../widget/plot_windows.go)

~~~go
type PlotPoint struct {
	Position gfx.Point
	Break    bool
}

type Plot struct {
	// contains filtered or unexported fields
}

func (p *Plot) Draw(f *host.Frame, b gfx.Rect, points []PlotPoint, color gfx.Color, marker int)
~~~

### [popover_windows.go](../widget/popover_windows.go)

~~~go
type Popover struct {
	Width, Height int32
	DrawContent   func(f *host.Frame, body gfx.Rect)
	Initial       host.CommandID
}

func OpenPopover(w *host.Window, anchor host.WidgetID, p Popover) bool
~~~

### [propgrid_windows.go](../widget/propgrid_windows.go)

~~~go
type PropKind uint8

const (
	PropReadOnly PropKind = iota
	PropText
	PropNumber
	PropBool
	PropSelect
)

type Property struct {
	Key       uint64
	Group     string
	Label     string
	Kind      PropKind
	TextValue string
	Edit      *host.Edit
	Number    *NumberEdit
	Checked   bool
	Items     []MenuItem
	Disabled  bool
}

type PropertyGrid struct {
	Properties    []Property
	Split         Split
	SplitCommand  host.CommandID
	ScrollCommand host.CommandID
	NumberDec     host.CommandID
	NumberInc     host.CommandID
	// contains filtered or unexported fields
}

func (p *PropertyGrid) Key(id host.WidgetID) uint64

func (p *PropertyGrid) Group(id host.WidgetID) string

func (p *PropertyGrid) ToggleGroup(group string) bool

func (p *PropertyGrid) Wheel(pt gfx.Point, delta int) bool

func (p *PropertyGrid) ScrollDrag(y int32, start bool) bool

func (p *PropertyGrid) SplitDrag(id host.WidgetID, cmd host.CommandID, pt gfx.Point, start bool) bool

func (p *PropertyGrid) OpenSelect(w *host.Window, id host.WidgetID) bool

func (p *PropertyGrid) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, b gfx.Rect)
~~~

### [scroll_windows.go](../widget/scroll_windows.go)

~~~go
type ScrollBar struct {
	// contains filtered or unexported fields
}

func (s *ScrollBar) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, track gfx.Rect, total, visible, offset int)

func (s *ScrollBar) Drag(y int32, start bool) int
~~~

### [scrollview_windows.go](../widget/scrollview_windows.go)

~~~go
type ScrollView struct {
	Offset int32
	// contains filtered or unexported fields
}

func (s *ScrollView) Draw(f *host.Frame, id host.WidgetID, barCmd host.CommandID, r gfx.Rect, contentHeight int32, body func(content, viewport gfx.Rect))

func (s *ScrollView) Wheel(pt gfx.Point, delta int, stepPx int32) bool

func (s *ScrollView) Drag(y int32, start bool) bool

func (s *ScrollView) EnsureVisible(itemTop, itemBottom int32)

func TextFieldIn(f *host.Frame, id host.WidgetID, e *host.Edit, r, viewport gfx.Rect) (host.State, error)
~~~

### [sidenav_windows.go](../widget/sidenav_windows.go)

~~~go
type NavItem struct {
	Command  host.CommandID
	Group    string
	Label    string
	Icon     gfx.Glyph
	DrawIcon func(f *host.Frame, r gfx.Rect, ink gfx.Color)
	Badge    string
	Disabled bool
}

type SideNav struct {
	Collapsed bool
	// contains filtered or unexported fields
}

type NavRail = SideNav

func (s *SideNav) Width(f *host.Frame) int32

func (s *SideNav) Toggle() bool

func (s *SideNav) Handle(cmd, toggleCmd host.CommandID) bool

func (s *SideNav) Wheel(pt gfx.Point, delta int) bool

func (s *SideNav) Drag(y int32, start bool) bool

func (s *SideNav) Draw(f *host.Frame, id host.WidgetID, toggleCmd, scrollCmd host.CommandID, r gfx.Rect, items []NavItem, active host.CommandID, feedback *Feedback)
~~~

### [slider_windows.go](../widget/slider_windows.go)

~~~go
type Slider struct {
	Min, Max, Step float64
	Value          float64
	Disabled       bool
	// contains filtered or unexported fields
}

func (s *Slider) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect) host.State

func (s *Slider) Drag(x int32, start bool) bool

func (s *Slider) StepBy(delta int) bool
~~~

### [status_windows.go](../widget/status_windows.go)

~~~go
type Tone uint8

const (
	ToneNeutral Tone = iota
	ToneAccent
	ToneSuccess
	ToneWarning
	ToneDanger
)

func Badge(f *host.Frame, r gfx.Rect, label string, tone Tone, dot bool) int32

func Alert(f *host.Frame, id host.WidgetID, closeCmd host.CommandID, r gfx.Rect, title, body string, tone Tone)

func EmptyState(f *host.Frame, id host.WidgetID, actionCmd host.CommandID, r gfx.Rect, title, detail, actionLabel string)

type StatusItem struct {
	Text  string
	Label string
	Tone  Tone
	Dot   bool
	Right bool
	Align gfx.Alignment
	Width int32
}

func StatusBar(f *host.Frame, r gfx.Rect, items []StatusItem)
~~~

### [table_batch_windows.go](../widget/table_batch_windows.go)

~~~go
var (
	ErrBatchUnsupported = errors.New("winui: source does not support atomic batch edits")
	ErrBatchNoEditor    = errors.New("winui: batch editing requires a configured CellEditor")
	ErrBatchNoSelection = errors.New("winui: no cell selection for batch edit")
	ErrBatchOutOfBounds = errors.New("winui: batch edit target is outside the grid")
	ErrBatchReadOnly    = errors.New("winui: batch edit target is not editable")
	ErrBatchStale       = errors.New("winui: batch edit request is stale")
	ErrBatchConflict    = errors.New("winui: batch edit expected value no longer matches")
	ErrBatchLimit       = errors.New("winui: batch edit exceeds limits")
	ErrBatchEditing     = errors.New("winui: finish or cancel the active cell edit first")
	ErrBatchNoUndo      = errors.New("winui: no batch edit to undo")
	ErrBatchNoRedo      = errors.New("winui: no batch edit to redo")
	ErrBatchInvalid     = errors.New("winui: invalid batch edit request")
)

type TableBatchEdit struct {
	Row, Column uint64
	Old, New    string
}

type TableBatchSource interface {
	TableRows
	TableVersion() uint64
	ApplyTableBatch(version uint64, edits []TableBatchEdit) error
}

type TableBatchError struct {
	Err        error
	Target     CellTarget
	ViewRow    int
	ViewColumn int
	Message    string
}

func (e *TableBatchError) Error() string

func (e *TableBatchError) Unwrap() error

type TableBatchResult struct {
	Applied int
	Version uint64
}

type TableBatchEditor struct {
	History *TableHistory
	Limits  TableTextLimits
}

type TableBatchRequest struct {
	// contains filtered or unexported fields
}

func (e *TableBatchEditor) Capture(t *Table, src TableRows, total int, cols []Column) (TableBatchRequest, error)

func (e *TableBatchEditor) PasteTSV(t *Table, src TableRows, total int, cols []Column, text string) (TableBatchResult, error)

func (e *TableBatchEditor) ApplyPaste(t *Table, src TableRows, total int, cols []Column, req TableBatchRequest, text string) (TableBatchResult, error)

func (e *TableBatchEditor) Fill(t *Table, src TableRows, total int, cols []Column, value string) (TableBatchResult, error)

func (e *TableBatchEditor) ApplyFill(t *Table, src TableRows, total int, cols []Column, req TableBatchRequest, value string) (TableBatchResult, error)

func (e *TableBatchEditor) Undo(t *Table, src TableRows, total int, cols []Column) (TableBatchResult, error)

func (e *TableBatchEditor) Redo(t *Table, src TableRows, total int, cols []Column) (TableBatchResult, error)
~~~

### [table_filter_windows.go](../widget/table_filter_windows.go)

~~~go
type ColumnFilterMode uint8

const (
	FilterContains ColumnFilterMode = iota

	FilterExact
)

type ColumnFilter struct {
	Column        uint64
	Text          string
	Mode          ColumnFilterMode
	CaseSensitive bool
}

var ErrTableFilterInvalid = errors.New("winui: invalid column filter")

type ColumnFilterSet struct {
	// contains filtered or unexported fields
}

func CompileColumnFilters(filters []ColumnFilter) (ColumnFilterSet, error)

func (s ColumnFilterSet) Empty() bool

func (s ColumnFilterSet) Len() int

func (s *ColumnFilterSet) Clear()

func (s ColumnFilterSet) Match(src TableRows, index int) bool

func (v *TableView) ResetFiltered(src TableRows, total int, filters ColumnFilterSet, keep func(index int) bool, compare func(a, b int) int)
~~~

### [table_history_windows.go](../widget/table_history_windows.go)

~~~go
const (
	DefaultTableHistorySteps = 64
	DefaultTableHistoryBytes = 1 << 20
)

type TableHistory struct {
	MaxSteps int
	MaxBytes int
	// contains filtered or unexported fields
}

func (h *TableHistory) Clear()

func (h *TableHistory) ClearRedo()

func (h *TableHistory) UndoSteps() int

func (h *TableHistory) RedoSteps() int

func (h *TableHistory) CanUndo() bool

func (h *TableHistory) CanRedo() bool

func (h *TableHistory) Bytes() int64
~~~

### [table_layout_windows.go](../widget/table_layout_windows.go)

~~~go
const TableLayoutVersion = 1

var (
	ErrTableLayoutVersion = errors.New("winui: unsupported table layout version")

	ErrTableLayoutInvalid = errors.New("winui: invalid table layout")
)

type TableLayout struct {
	Version int
	Columns []ColumnState
	Frozen  int
	SortKey uint64
	SortDir int
}

func SaveTableLayout(cols []Column, frozen int, sortKey uint64, sortDir int) TableLayout

func RestoreTableLayout(cols []Column, layout TableLayout) error

func (t *Table) SaveLayout(cols []Column) TableLayout

func (t *Table) RestoreLayout(src TableRows, total int, cols []Column, layout TableLayout) error
~~~

### [table_tsv_windows.go](../widget/table_tsv_windows.go)

~~~go
const (
	DefaultTableTextMaxBytes = 1 << 20
	DefaultTableTextMaxRows  = 4096
	DefaultTableTextMaxCols  = 256
	DefaultTableTextMaxCells = 65536
)

type TableTextLimits struct {
	MaxBytes int
	MaxRows  int
	MaxCols  int
	MaxCells int
}

var (
	ErrTableTSVEmpty = errors.New("winui: empty TSV text")

	ErrTableTSVQuote = errors.New("winui: malformed TSV quoted field")

	ErrTableTSVRagged = errors.New("winui: TSV rows have different column counts")

	ErrTableTSVLimit = errors.New("winui: TSV text exceeds limits")
)

func ParseTableTSV(text string, limits TableTextLimits) ([][]string, error)
~~~

### [tags_windows.go](../widget/tags_windows.go)

~~~go
type TagChip struct {
	Label   string
	Text    string
	Command host.CommandID
}

type MultiSelect struct {
	Items       []MenuItem
	Placeholder string
	Disabled    bool
	// contains filtered or unexported fields
}

func (m *MultiSelect) Selected() []host.CommandID

func (m *MultiSelect) Toggle(cmd host.CommandID) bool

func (m *MultiSelect) Open(w *host.Window) bool

func (m *MultiSelect) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect) host.State

type TagInput struct {
	Tags    []string
	Edit    host.Edit
	MaxTags int
	// contains filtered or unexported fields
}

func (t *TagInput) Add(text string) bool

func (t *TagInput) Commit() bool

func (t *TagInput) Remove(cmd host.CommandID) bool

func (t *TagInput) Draw(f *host.Frame, id host.WidgetID, submitCmd host.CommandID, r, viewport gfx.Rect) error
~~~

### [text_search_async_windows.go](../widget/text_search_async_windows.go)

~~~go
type SearchStats struct {
	Query         string
	MatchCase     bool
	Searching     bool
	Partial       bool
	CachedMatches int
	TotalFound    int64
	ScanCursor    int
	ScannedLines  int64
	ActiveWorkers int
	Generation    uint64
}
~~~

### [text_search_windows.go](../widget/text_search_windows.go)

~~~go
type LineMatch struct {
	Index     int
	LineID    uint64
	StartByte int
	EndByte   int
}

type SearchOptions struct {
	MatchCase bool

	MaxMatches int

	BatchLines int
}
~~~

### [text_view_char_windows.go](../widget/text_view_char_windows.go)

~~~go
type CharacterRange struct {
	StartLine, StartByte int
	EndLine, EndByte     int
}

type TextRangeWriter interface {
	WriteTextRange(ctx context.Context, dst io.Writer, startLine, startByte, endLine, endByte int, opt SelectionWriteOptions) (int64, error)
}

func (v *TextView) SetCharacterSelectionEnabled(enabled bool)

func (v *TextView) CharacterSelectionEnabled() bool

func (v *TextView) SetCharacterSelection(anchorRow, anchorByte, activeRow, activeByte int) bool

func (v *TextView) ClearCharacterSelection()

func (v *TextView) CharacterSelection() (anchorRow, anchorByte, activeRow, activeByte int, ok bool)

func (v *TextView) CharacterRange(src LogSource) (CharacterRange, bool)

func WriteCharacterRangeTo(ctx context.Context, dst io.Writer, src LogSource, cr CharacterRange, opt SelectionWriteOptions) (int64, error)

func CharacterRangeTextBounded(src LogSource, cr CharacterRange, maxBytes int64) (text string, truncated bool)

func (v *TextView) SetWrap(enabled bool)

func (v *TextView) WrapEnabled() bool

func (v *TextView) PointerDown(id host.WidgetID, pt gfx.Point, shift bool) bool

func (v *TextView) PointerDrag(pt gfx.Point) bool
~~~

### [textview_windows.go](../widget/textview_windows.go)

~~~go
const DefaultShortCopyMaxBytes int64 = 256 * 1024

type SelectionWriteOptions struct {
	ChunkBytes int
}

func WriteSelectionTo(ctx context.Context, dst io.Writer, src LogSource, startRow, endRow int, opt SelectionWriteOptions) (written int64, err error)

type TextView struct {
	Offset     int
	OffsetX    int32
	Follow     bool
	ShowLineNo bool
	Anchor     int
	Active     int
	// contains filtered or unexported fields
}

func (v *TextView) ViewRect() gfx.Rect

func (v *TextView) VisibleRows() int

func (v *TextView) ScrollToBottom()

func (v *TextView) SetShowLineNo(show bool)

func (v *TextView) ScrollHorizontal(delta int32) bool

func (v *TextView) SetSelection(anchor, active int)

func (v *TextView) Click(id host.WidgetID, shift bool) bool

func (v *TextView) SetSource(w *host.Window, src LogSource)

func (v *TextView) NotifySourceUpdated(w *host.Window, src LogSource)

func (v *TextView) SelectedTextBounded(src LogSource, maxBytes int64) (text string, truncated bool)

func (v *TextView) WriteSelectedTo(ctx context.Context, dst io.Writer, src LogSource, opt SelectionWriteOptions) (int64, error)

func (v *TextView) SetSearchOptions(opt SearchOptions)

func (v *TextView) SetSearch(w *host.Window, src LogSource, query string, matchCase bool, opt ...SearchOptions)

func (v *TextView) CancelSearch()

func (v *TextView) ClearSearch()

func (v *TextView) StepSearchBatch(src LogSource) bool

func (v *TextView) NextMatch(w *host.Window, src LogSource) bool

func (v *TextView) PrevMatch(w *host.Window, src LogSource) bool

func (v *TextView) SearchStats() SearchStats

func (v *TextView) SearchMatches() []LineMatch

func (v *TextView) CurrentMatch() (LineMatch, bool)

func (v *TextView) JumpToLine(line int) bool

func (v *TextView) CurrentMatchPosition(src LogSource) (line, column int, ok bool)

func (v *TextView) SearchQuery() string

func (v *TextView) Wheel(pt gfx.Point, delta int) bool

func (v *TextView) IsScrollBar(id host.WidgetID) bool

func (v *TextView) Drag(y int32, start bool) bool

func (v *TextView) IsHScrollBar(id host.WidgetID) bool

func (v *TextView) HDrag(x int32, start bool) bool

func (v *TextView) Key(w *host.Window, ev host.KeyEvent) bool

func (v *TextView) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, b gfx.Rect, src LogSource)
~~~

### [tree_windows.go](../widget/tree_windows.go)

~~~go
type TreeNode struct {
	Key      uint64
	Label    string
	Depth    int
	Expanded bool
}

type Tree struct {
	Offset, Visible int
	Selected        uint64
	// contains filtered or unexported fields
}

func (t *Tree) Reset(nodes []TreeNode) error

func (t *Tree) Toggle(key uint64) bool

func (t *Tree) Count() int

func (t *Tree) Node(id host.WidgetID) uint64

func (t *Tree) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, b gfx.Rect)
~~~

### [treetable_windows.go](../widget/treetable_windows.go)

~~~go
type TreeTableNode struct {
	Key      uint64
	Depth    int
	Expanded bool
	HasChild bool
}

type TreeTableRows interface {
	CellText(key uint64, column uint64) string
}

type TreeTable struct {
	Table
	// contains filtered or unexported fields
}

func (t *TreeTable) Reset(nodes []TreeTableNode) error

func (t *TreeTable) Count() int

func (t *TreeTable) Toggle(key uint64) bool

func (t *TreeTable) Node(id host.WidgetID) uint64

func (t *TreeTable) Rows() TableRows

func (t *TreeTable) Wheel(pt gfx.Point, delta int) bool

func (t *TreeTable) Draw(f *host.Frame, id host.WidgetID, cmd, toggleCmd host.CommandID, b gfx.Rect, cols []Column, src TreeTableRows)
~~~
