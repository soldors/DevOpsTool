#include "textflag.h"

// The Windows x64 ABI puts the two doubles in XMM1/XMM2. Pass their bits to
// the standard Go callback bridge in the corresponding integer registers.
TEXT ·uiaPointThunk(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ X1, DX
	MOVQ X2, R8
	MOVQ ·uiaPointCallback(SB), AX
	JMP AX

TEXT ·uiaPointThunkAddress(SB), NOSPLIT, $0-8
	LEAQ ·uiaPointThunk(SB), AX
	MOVQ AX, ret+0(FP)
	RET
