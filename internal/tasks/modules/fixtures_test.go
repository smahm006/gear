package modules

import (
	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/inventory"
)

func newDebianConn() *debianConnFake {
	return &debianConnFake{
		osRelease: "PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\n" +
			"NAME=\"Debian GNU/Linux\"\n" +
			"VERSION_ID=\"13\"\n" +
			"ID=debian\n",
	}
}

func localTestConnection() connection.Connection {
	return connection.NewTaskConnection(connection.NewLocal(inventory.NewHost("localhost")), "")
}
