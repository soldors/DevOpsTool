package main

// cancelWindowWork runs on the window thread after new callbacks are disabled.
// Backend services finish their own cleanup after the message loop exits.
func (d *nativeWindow) cancelWindowWork() {
	d.dismissSQLCompletion()
	d.cancelExport()
	if d.live != nil {
		if d.live.cancel != nil {
			d.live.cancel()
		}
		if d.live.api != nil {
			d.live.api.cancel()
		}
	}
	d.cancelLiveConnTest()
	if d.sshLive != nil {
		d.sshLive.cancel()
	}
	for _, sess := range d.app.ssh.sessions {
		d.cancelSSHWork(sess)
		sess.gen++
		sess.sftpTrans = nil
	}
	d.app.api.pending = false
	d.app.api.viewID++
}
