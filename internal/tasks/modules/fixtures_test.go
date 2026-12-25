package modules

func newDebianConn() *debianConnFake {
	return &debianConnFake{
		osRelease: "PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\n" +
			"NAME=\"Debian GNU/Linux\"\n" +
			"VERSION_ID=\"13\"\n" +
			"ID=debian\n",
	}
}
