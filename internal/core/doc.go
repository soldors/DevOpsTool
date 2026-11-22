// Package core 定义 OpsTool 的业务模型、服务契约和事件语义。
//
// 数据所有权（冻结契约，见 tasks/long-run/integration-contract.md）：
//
//   - UI 拥有查询标签草稿、光标、滚动、分栏与结果视图状态。
//   - 执行服务拥有上下文、连接和运行状态；每次运行冻结 sessionID、runID、
//     assetID、目标库、权限和所选 SQL。首期全局同时运行一条任务。
//   - 事件从后台 goroutine 发布，UI 在自己的线程消费；事件只携带
//     ID 和状态，接收方不得阻塞发布者。
//   - ResultSnapshot 不可变，服务发布后不再修改；消费方只读。
//   - 凭据本体只在后端服务内流转，不出现在事件、日志和错误文案里。
package core
