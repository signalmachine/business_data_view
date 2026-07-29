package main

import (
	"context"
	"log"

	"github.com/kardianos/service"
)

type program struct {
	cancel context.CancelFunc
}

func (p *program) Start(s service.Service) error {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	go p.run(ctx)
	return nil
}

func (p *program) run(ctx context.Context) {
	log.Println("[Service]: Starting Tally Connector background daemon...")
	startConnectorDaemon(ctx)
}

func (p *program) Stop(s service.Service) error {
	log.Println("[Service]: Stopping Tally Connector service...")
	if p.cancel != nil {
		p.cancel()
	}
	return nil
}
