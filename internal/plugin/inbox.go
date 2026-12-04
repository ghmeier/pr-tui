package plugin

import "sync"

// inbox carries items from any goroutine to the update loop, one listener at a time. It is how
// published events and tool calls reach the model.
type inbox[Item any] struct {
	mutex sync.Mutex
	// queue holds the items that the listener has not taken yet, oldest first.
	queue []Item
	// wake has room for one signal, so a sender never blocks and the listener never misses an item
	// that was queued while it was busy.
	wake chan struct{}
}

func newInbox[Item any]() *inbox[Item] {
	return &inbox[Item]{wake: make(chan struct{}, 1)}
}

func (box *inbox[Item]) send(item Item) {
	box.mutex.Lock()
	box.queue = append(box.queue, item)
	box.mutex.Unlock()
	select {
	case box.wake <- struct{}{}:
	default:
	}
}

// receive waits until an item is queued and returns everything queued by then.
func (box *inbox[Item]) receive() []Item {
	for {
		<-box.wake
		box.mutex.Lock()
		items := box.queue
		box.queue = nil
		box.mutex.Unlock()
		if len(items) > 0 {
			return items
		}
	}
}
