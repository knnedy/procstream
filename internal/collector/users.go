package collector

import (
	"os/user"
	"strconv"
	"sync"
)

// userCache maps user IDs to names once; the pure-Go lookup re-reads /etc/passwd on every call.
type userCache struct {
	mu    sync.Mutex
	names map[int32]string
}

func (c *userCache) name(uid int32) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n, ok := c.names[uid]; ok {
		return n
	}
	if c.names == nil {
		c.names = map[int32]string{}
	}
	n := strconv.Itoa(int(uid)) // unknown users show their number, as ps does
	if u, err := user.LookupId(n); err == nil {
		n = u.Username
	}
	c.names[uid] = n
	return n
}
