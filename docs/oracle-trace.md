# Oracle 诊断与指定会话 SQL Trace

## 查看计划和锁

在「追踪」打开 Oracle 资产，选中事件，点击「Oracle 诊断」。

- 「查看缓存执行计划」以实例、SQL_ID、子游标定位当前缓存计划，可查看操作树、估算行数、成本与谓词。不会重放 SQL。计划可能已老化或发生变化。
- 「当前锁定对象」需要活跃会话记录。通过 SID、SERIAL# 和实例核对当前会话，显示该会话及直接阻塞者可见的对象锁。未显示名称时可用对象 ID 排查。对象锁不能单独证明阻塞原因。
- 「资源排行」按当前筛选集生成快照，最多显示前 100 组。慢样本数按每个样本的均耗与慢查询阈值比较。无执行次数的样本按其耗时判断。首次观测的游标累计值可能早于追踪起点。活跃会话反复采样会重复计算同一次调用，故排除在聚合外。

切换采集模式前请先停止。诊断结果在底部显示，鼠标滚轮翻阅，点击详情页签返回。

## 跟踪一次业务操作

1. 使用有相应权限的非只读连接。普通采样只读。服务端 SQL Trace 还需要能查看本实例的 V$SESSION、V$PROCESS 并调用 DBMS_MONITOR。由 DBA 按实际范围评估授权。
2. 「指定会话 SQL Trace」列出当前实例的独立服务器会话，包含空闲连接。按用户名、机器、程序核对业务会话。也可在活跃会话模式选中一行后点击「跟踪所选 SID」。
3. 确认实例、SID、序列号。看到录制中再触发业务。单个程序实例同时只跟踪一个目标。RAC 需要连接到目标所在实例。业务连接池如切换会话，该目标以外的调用不会被包含。
4. 点击「停止 SQL Trace」，或等待 60 秒。停止、暂停所属采集、关闭标签或正常退出都会请求停采。已有跟踪的目标会被拒绝。等待事件开启，绑定值转储关闭。SQL 字面量仍可能包含敏感信息。
5. 复制服务端路径，在有权限的情况下通过 SFTP 或 DBA 获取文件，再从「Oracle 诊断」或左侧记录页导入。应用不会自动下载或删除服务器文件。已有文件可能含早期的其他记录，请核对时间和会话。快照和 CSV 包含 SQL 正文，按敏感数据保管。

定时器运行于客户端。断电、强制结束进程或网络故障可能导致服务端跟踪持续。若停采未确认，请 DBA 在对应实例核对 V$SESSION 中的 SID、SERIAL# 和 SQL_TRACE，确定归属后使用 DBMS_MONITOR.SESSION_TRACE_DISABLE 停止该次跟踪。

## 文件口径

支持 Oracle SQL Trace 文本中的顶层 EXEC 记录，每次执行合并同一游标后续 FETCH，累计耗时、CPU、缓冲读、磁盘读和行数。不含 PARSE 耗时。保留错误码及最近一次匹配的等待事件。无游标解析段时可能没有 SQL 文本。时间按文件时间标记与 tim 差值估算，缺失时无绝对时间。单文件和展开 SQL 各限 64 MiB，最多 10,000 条执行记录，超限请按完整游标段拆分。

## 实库验证

在隔离的测试库使用 OPSTOOL_ORACLE_LIVE=1，并配置 OPSTOOL_ORACLE_HOST、OPSTOOL_ORACLE_USER、OPSTOOL_ORACLE_PASSWORD、OPSTOOL_ORACLE_SERVICE。先运行只读测试。

`go test -v -count=1 -run '^TestLiveOracleTraceViews$' ./internal/adapters/oracle`

额外显式设置 OPSTOOL_ORACLE_TRACE_LIVE=1 后可执行服务端测试。它只对测试新建的独立会话开启 SQL Trace，读取跟踪状态并停采，在服务器留下诊断文件。请检查输出中确实执行了测试，缺少配置时会跳过。

`go test -v -count=1 -run '^TestLiveOracleDedicatedTrace$' ./internal/adapters/oracle`

参考 [Oracle DBMS_MONITOR](https://docs.oracle.com/en/database/oracle/oracle-database/19/arpls/DBMS_MONITOR.html)、[V$SESSION](https://docs.oracle.com/en/database/oracle/oracle-database/19/refrn/V-SESSION.html)、[V$SQL_PLAN](https://docs.oracle.com/en/database/oracle/oracle-database/19/refrn/V-SQL_PLAN.html) 和 [V$LOCKED_OBJECT](https://docs.oracle.com/en/database/oracle/oracle-database/19/refrn/V-LOCKED_OBJECT.html)。
