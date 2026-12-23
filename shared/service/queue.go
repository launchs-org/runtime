package service

import (
	"sync"

	"github.com/launchs-org/shared/model"
)

// Queue は、見直すものを、届いた順に1つずつ渡す。待っている間に同じものがまた届いたら、1つにまとめる。
//
// メモリの中だけに持ち、止まると消える。正しい状態は DB と基盤の側にあり、始めるときに全部を見直すので、残す必要は無い。
type Queue struct {
	mutex   sync.Mutex
	open    bool
	order   []model.Change
	waiting map[model.Change]bool
	ready   chan struct{} // 渡すものがある合図。1つ溜まっていれば、それ以上は溜めない
}

// NewQueue は Queue を作る。Open するまでは、届いたものを捨てる。
func NewQueue() *Queue {
	return &Queue{waiting: map[model.Change]bool{}, ready: make(chan struct{}, 1)}
}

// Open は、空にして受け取り始める。使う側がいない間(リーダーでない間)に、溜まり続けないようにするため。
func (queue *Queue) Open() {
	queue.reset(true)
}

// Close は、受け取るのをやめて、残りを捨てる。
func (queue *Queue) Close() {
	queue.reset(false)
}

// reset は、中身を空にして、受け取るかどうかを決める。
func (queue *Queue) reset(open bool) {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	queue.open, queue.order, queue.waiting = open, nil, map[model.Change]bool{}
}

// Add は、見直すものを足す。もう待っていれば何もしない。待たせないので、変化を受け取る所から呼んでよい。
func (queue *Queue) Add(change model.Change) {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	if !queue.open || queue.waiting[change] {
		return
	}
	queue.waiting[change] = true
	queue.order = append(queue.order, change)
	queue.signal()
}

// Take は、次に見直すものを1つ取り出す。無ければ false。
// 仕事を始める前に取り出すので、見直している間にまた変われば、もう一度積まれる(途中の変化を見落とさない)。
func (queue *Queue) Take() (model.Change, bool) {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	if len(queue.order) == 0 {
		return model.Change{}, false
	}
	change := queue.order[0]
	queue.order = queue.order[1:]
	delete(queue.waiting, change)
	if len(queue.order) > 0 {
		queue.signal()
	}
	return change, true
}

// Ready は、取り出せるものがあるときに合図が届く通路を返す。空のときに届くこともあるので、Take の結果を見ること。
func (queue *Queue) Ready() <-chan struct{} {
	return queue.ready
}

// signal は、取り出せるものがあることを知らせる。mutex を持って呼ぶ。
func (queue *Queue) signal() {
	select {
	case queue.ready <- struct{}{}:
	default:
	}
}
