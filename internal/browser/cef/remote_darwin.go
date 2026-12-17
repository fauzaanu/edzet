//go:build darwin && cgo

package cef

/*
#include <stdlib.h>
void edzet_page_request(const char *tab, int id, const char *json);
void edzet_page_finish(int id);
*/
import "C"

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"unsafe"
)

var pageSeq atomic.Uint32
var pagePending sync.Map

//export edzetPagePending
func edzetPagePending(id C.int) C.int {
	if _, ok := pagePending.Load(id); ok {
		return 1
	}
	return 0
}

//export edzetPageReply
func edzetPageReply(id C.int, ptr unsafe.Pointer, n C.size_t) {
	ch, ok := pagePending.LoadAndDelete(id)
	if !ok {
		return
	}
	var data []byte
	if ptr != nil && n <= 32<<20 {
		data = C.GoBytes(ptr, C.int(n))
	}
	ch.(chan []byte) <- data
}

func (darwinLoader) callPage(ctx context.Context, tab, method string, params, out any) error {
	id := C.int(1 + pageSeq.Add(1)%0x7ffffffe)
	payload, err := json.Marshal(map[string]any{"id": int(id), "method": method, "params": params})
	if err != nil {
		return err
	}
	reply := make(chan []byte, 1)
	pagePending.Store(id, reply)
	defer func() {
		pagePending.Delete(id)
		C.edzet_page_finish(id)
	}()
	target, message := C.CString(tab), C.CString(string(payload))
	C.edzet_page_request(target, id, message)
	C.free(unsafe.Pointer(target))
	C.free(unsafe.Pointer(message))
	select {
	case <-ctx.Done():
		return ctx.Err()
	case data := <-reply:
		return decodePageReply(data, out)
	}
}
