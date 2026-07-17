package store

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"

	"reqtap/hook"
)

type Persistence struct {
	mu       sync.RWMutex
	filePath string
	store    *hook.RuleStore
}

func NewPersistence(filePath string) *Persistence {
	return &Persistence{
		filePath: filePath,
		store:    hook.NewRuleStore(),
	}
}

func (p *Persistence) Load() (*hook.RuleStore, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	data, err := os.ReadFile(p.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			p.store = hook.NewRuleStore()
			return p.store, nil
		}
		return nil, fmt.Errorf("read rules file: %w", err)
	}

	var rs hook.RuleStore
	if err := json.Unmarshal(data, &rs); err != nil {
		return nil, fmt.Errorf("parse rules file: %w", err)
	}

	p.store = &rs
	return p.store, nil
}

func (p *Persistence) Save(store *hook.RuleStore) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal rules: %w", err)
	}

	tmpFile := p.filePath + ".tmp"
	if err := os.WriteFile(tmpFile, data, 0644); err != nil {
		return fmt.Errorf("write temp file: %w", err)
	}

	if err := os.Rename(tmpFile, p.filePath); err != nil {
		return fmt.Errorf("rename file: %w", err)
	}

	p.store = store
	return nil
}

func (p *Persistence) GetStore() *hook.RuleStore {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.store
}

func (p *Persistence) FilePath() string {
	return p.filePath
}
