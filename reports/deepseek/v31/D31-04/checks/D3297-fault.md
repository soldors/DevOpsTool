# D3297 故障场景按最短步骤复现
- provider 未激活: d.providerShouldActivate()==false → GDI 路径(D3253/D3294)。
- 计数API负值: gdiObjectCount<0 判失败(D3290)。
- 外部持有关闭: D3267 复现(内部释放外部保留)。
