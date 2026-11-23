# V1010 · 集成契约
产品代码零改动。新增 ui_v10_modules_final_windows_test.go（4 回归）。
250 轮台账对账：五包 CSV 完整，SHA 连续，无占位。
复验：go test ./cmd/opstool/ -run "TestV1010|TestV810|TestV708" -v
