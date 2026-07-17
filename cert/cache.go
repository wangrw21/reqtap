package cert

import (
	"crypto/tls"
	"sync"
)

type Cache struct {
	mu    sync.Mutex
	ca    *CA
	cache map[string]*tls.Certificate
}

func NewCache(ca *CA) *Cache {
	return &Cache{
		ca:    ca,
		cache: make(map[string]*tls.Certificate),
	}
}

func (c *Cache) Get(host string) (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	host = extractHost(host)

	if cert, ok := c.cache[host]; ok {
		return cert, nil
	}

	cert, err := c.ca.CreateCert(host)
	if err != nil {
		return nil, err
	}

	c.cache[host] = cert
	return cert, nil
}
