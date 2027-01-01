package command

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

type deliveryProgress struct {
	out           io.Writer
	mu            sync.Mutex
	part          string
	share         float64
	active        bool
	stop, stopped chan struct{}
}

func startDeliveryProgress(out io.Writer, verb string, immediate bool) *deliveryProgress {
	if out == nil {
		out = io.Discard
	}
	p := &deliveryProgress{out: out, part: verb + " snapshot", active: immediate, stop: make(chan struct{}), stopped: make(chan struct{})}
	if immediate {
		p.write()
	}
	go func() {
		defer close(p.stopped)
		tick := time.NewTimer(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				p.mu.Lock()
				p.active = true
				p.write()
				p.mu.Unlock()
				tick.Reset(4 * time.Second)
			case <-p.stop:
				return
			}
		}
	}()
	return p
}

func (p *deliveryProgress) write() {
	fmt.Fprintf(p.out, "%s %.2f%%\n", p.part, p.share*100)
}

func (p *deliveryProgress) update(part string, share float64, completed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.part, p.share = strings.ReplaceAll(strings.ReplaceAll(part, "\n", " "), "\r", " "), max(share, p.share)
	if completed && p.active {
		p.write()
	}
}

func (p *deliveryProgress) finish() {
	close(p.stop)
	<-p.stopped
}
