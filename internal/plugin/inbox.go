package plugin

import "sync"

type inbox[Item any] struct {
	mutex sync.Mutex
	queue []Item
	wake  chan struct{}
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
