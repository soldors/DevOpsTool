# C3697 · 异常定位表
| 现象 | errorKind | 判定来源 | 用户可见文案 |
| 连不上库 | address | 驱动返回地址/DNS 错误 | 无法连接数据库，请检查地址与网络 |
| 证书失败 | tls | TLS 握手错误 | TLS 或证书校验失败 |
| 认证失败 | auth | 28P01/密码错误 | 数据库认证失败 |
| 权限拒绝 | permission | 42501/25006 | 数据库拒绝本次只读操作 |
| SQL 语法 | invalid | 42601 | 执行请求或 SQL 无效 |
| 用户取消 | canceled | context.Canceled | 执行已取消 |
| 超时 | timeout | context.DeadlineExceeded | 执行已超时 |
| 对象/凭据缺失 | notfound | 解析器未命中 | 目标对象或凭据不存在 |


