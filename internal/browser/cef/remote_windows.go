package cef

import (
	"context"
	"encoding/json"
)

func (l *windowsLoader) callPage(ctx context.Context, id, method string, params, out any) error {
	data, err := json.Marshal(params)
	if err != nil {
		return err
	}
	reply := make(chan string, 1)
	err = l.withTab(id, func(tab *windowsTab) error {
		if !tab.visibilityKnown || !tab.shown || tab.view == nil {
			return errPageUnavailable
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return callDevTools(tab.view, "", method, string(data), func(s string, err error) {
			if err != nil {
				s = ""
			}
			reply <- s
		})
	})
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case s := <-reply:
		return decodePageReply([]byte(s), out)
	}
}
