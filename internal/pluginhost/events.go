package pluginhost

import (
	"fmt"

	"github.com/marein/dev-cockpit/plugin"
)

// definedSources mirrors the plugin package's Event constants.
var definedSources = map[string]bool{
	plugin.EventJob:     true,
	plugin.EventCoder:   true,
	plugin.EventCompose: true,
	plugin.EventForge:   true,
}

type eventHandler struct {
	sources map[string]bool
	handle  func(plugin.Event)
}

func (s *Serve) AddEventHandler(sources []string, handler func(plugin.Event)) {
	s.add()
	if handler == nil || len(sources) == 0 {
		panic(fmt.Sprintf("plugin %s: AddEventHandler needs a source and a handler", s.id))
	}
	set := map[string]bool{}
	for _, source := range sources {
		if !definedSources[source] {
			panic(fmt.Sprintf("plugin %s: unknown event source %q", s.id, source))
		}
		set[source] = true
	}
	s.handlers = append(s.handlers, eventHandler{sources: set, handle: handler})
}

// maxEventStreams bounds the event streams one external plugin holds open.
const maxEventStreams = 8

func (s *supervisor) openStream() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.streams >= maxEventStreams {
		return false
	}
	s.streams++
	return true
}

func (s *supervisor) closeStream() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.streams--
}
