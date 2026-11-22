//go:build windows

package credentials

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// dpapiProtector 使用 Windows DPAPI（crypt32.dll）按当前用户作用域
// 保护数据。Win7 SP1 及以上可用，不需要 CGO 与外部依赖。
type dpapiProtector struct {
	entropy []byte
}

// entropyScope 是附加熵；不同程序使用不同熵值，防止把密文复制到
// 其他程序内解密（隔离）。
var entropyScope = []byte("OpsTool credential scope v1")

const cryptProtectUIForbidden = 0x1

// blob 对应 Win32 DATA_BLOB（DWORD cbData; BYTE* pbData）。
type blob struct {
	Size   uint32
	Buffer *byte
}

// SystemProtector 返回当前平台的受保护存储实现。
func SystemProtector() Protector { return &dpapiProtector{entropy: entropyScope} }

// entropyBlob 返回附加熵的 DATA_BLOB（pOptionalEntropy 是结构体指针，
// 不能直接传裸数据指针）。
func (p *dpapiProtector) entropyBlob() blob {
	if len(p.entropy) == 0 {
		return blob{}
	}
	return blob{Size: uint32(len(p.entropy)), Buffer: &p.entropy[0]}
}

func (p *dpapiProtector) Protect(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, errors.New("待加密凭据内容为空")
	}
	in := blob{Size: uint32(len(plain)), Buffer: &plain[0]}
	var out blob
	entropy := p.entropyBlob()
	r, _, callErr := cryptProtectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0, // 描述
		uintptr(unsafe.Pointer(&entropy)),
		0, // 保留
		0, // 提示结构
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, fmt.Errorf("CryptProtectData: %w", callErr)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Buffer)))
	data := make([]byte, out.Size)
	copy(data, unsafe.Slice(out.Buffer, out.Size))
	return data, nil
}

func (p *dpapiProtector) Unprotect(blobData []byte) ([]byte, error) {
	if len(blobData) == 0 {
		return nil, errors.New("凭据密文为空")
	}
	in := blob{Size: uint32(len(blobData)), Buffer: &blobData[0]}
	var out blob
	entropy := p.entropyBlob()
	r, _, callErr := cryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0, // 描述输出
		uintptr(unsafe.Pointer(&entropy)),
		0, // 保留
		0, // 提示结构
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, fmt.Errorf("CryptUnprotectData: %w", callErr)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Buffer)))
	data := make([]byte, out.Size)
	copy(data, unsafe.Slice(out.Buffer, out.Size))
	return data, nil
}

var (
	crypt32            = windows.NewLazySystemDLL("crypt32.dll")
	cryptProtectData   = crypt32.NewProc("CryptProtectData")
	cryptUnprotectData = crypt32.NewProc("CryptUnprotectData")
)
