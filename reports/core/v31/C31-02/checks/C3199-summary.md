# C3199 双架构驱动调用构建

- amd64：`GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o D:/Codes/DevOpsTool/.cache/v31-core-build/C31-02/opstool-amd64.exe ./cmd/opstool`，成功。
- x86：`GOOS=windows GOARCH=386 CGO_ENABLED=0 go build -trimpath -o D:/Codes/DevOpsTool/.cache/v31-core-build/C31-02/opstool-x86.exe ./cmd/opstool`，成功。
- 两个构建日志 0 字节；SHA256 见 `C3199-sha256.txt`。
- 候选留在工作树外；本轮只声明编译，不声明运行期冒烟。
