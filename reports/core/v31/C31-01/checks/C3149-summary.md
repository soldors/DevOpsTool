# C3149 双架构编译

- amd64：`GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o D:/Codes/DevOpsTool/.cache/v31-core-build/C31-01/opstool-amd64.exe ./cmd/opstool`
- x86：`GOOS=windows GOARCH=386 CGO_ENABLED=0 go build -trimpath -o D:/Codes/DevOpsTool/.cache/v31-core-build/C31-01/opstool-x86.exe ./cmd/opstool`
- 两个构建均成功，日志 `C3149-build-amd64.txt`、`C3149-build-x86.txt` 为 0 字节。
- 候选留在工作树外；SHA256 见 `C3149-sha256.txt`。
