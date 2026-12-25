package engine

import (
	"fmt"

	"github.com/smahm006/gear/internal/connection"
)

func newHosts(names ...string) []*Host {
	conn := connection.NewAbsent()
	hosts := make([]*Host, len(names))
	for i, name := range names {
		hosts[i] = &Host{Name: name, Conn: conn, Vars: map[string]interface{}{"host": name}}
	}
	return hosts
}

func numberedHosts(n int) []*Host {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("host-%d", i)
	}
	return newHosts(names...)
}
