package ssh

import (
	"net"

	gossh "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// sshAgentConnOpen 可被测试替换，用来注入受控的本机 Agent 管道连接。
var sshAgentConnOpen = openAgentConn

// sshStartAgentForwarding 建立本机 Agent 连接并向目标会话注册转发请求。
// 返回的 net.Conn 必须由 Session 在关闭时释放。
func sshStartAgentForwarding(client *gossh.Client, sess *gossh.Session) (net.Conn, error) {
	agConn, err := sshAgentConnOpen()
	if err != nil {
		return nil, err
	}
	if err := agent.ForwardToAgent(client, agent.NewClient(agConn)); err != nil {
		_ = agConn.Close()
		return nil, err
	}
	if err := agent.RequestAgentForwarding(sess); err != nil {
		_ = agConn.Close()
		return nil, err
	}
	return agConn, nil
}
