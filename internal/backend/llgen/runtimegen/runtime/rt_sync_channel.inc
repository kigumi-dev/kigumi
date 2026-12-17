// A channel's state is shared by its Sender, Receiver and wait Futures; every field but refs belongs to the scheduler lock.
typedef struct kg_chan kg_chan;
typedef struct kg_chanwait kg_chanwait;
#ifdef KIGUMI_CAP_TASK_EXECUTOR
// A waiter holds a reference on its task, so a wake after the task ended still touches live memory.
typedef struct kg_waiter {
    kgtask* task;
    kg_chanwait* wait;
} kg_waiter;
typedef struct kg_waiters {
    kg_waiter* items;
    int head, n, cap;
} kg_waiters;
#endif
struct kg_chan {
    KG_AINT refs;
    val* ring;
    int64_t cap, len, head, slots;
    int receiver_taken, receiver_gone, senders_gone;
#ifdef KIGUMI_CAP_TASK_EXECUTOR
    kg_waiters recv_w, send_w;
#endif
};
struct kg_chanwait {
    kg_chan* ch;
    val value;
    int recv;
#ifdef KIGUMI_CAP_TASK_EXECUTOR
    kg_waiters* registered;
    int signaled;
#endif
};
enum { CHAN_STORED, CHAN_FULL, CHAN_CLOSED };
#define CHAN_MAX_CAPACITY ((int64_t)1 << 40)
#ifdef KIGUMI_CAP_TASK_EXECUTOR
static void waiters_add_locked(kg_waiters* w, kgtask* t, kg_chanwait* cw) {
    if (w->head + w->n == w->cap) {
        if (w->n == w->cap) {
            w->cap = w->cap ? w->cap * 2 : 4;
            w->items = realloc(w->items, (size_t)w->cap * sizeof(kg_waiter));
            if (!w->items) rt_fatal("out of memory");
        }
        memmove(w->items, w->items + w->head, (size_t)w->n * sizeof(kg_waiter));
        w->head = 0;
    }
    KG_INC(t->refs);
    w->items[w->head + w->n] = (kg_waiter){t, cw};
    w->n++;
    cw->registered = w;
}
static void waiters_remove_locked(kg_chanwait* cw) {
    kg_waiters* w = cw->registered;
    if (!w) return;
    cw->registered = NULL;
    for (int i = 0; i < w->n; i++)
        if (w->items[w->head + i].wait == cw) {
            task_unref(w->items[w->head + i].task);
            memmove(&w->items[w->head + i], &w->items[w->head + i + 1], (size_t)(w->n - i - 1) * sizeof(kg_waiter));
            w->n--;
            return;
        }
}
static void waiter_wake_locked(kg_waiter x) {
    x.wait->signaled = 1;
    task_wake(x.task);
}
// A freed slot or a stored value is for the first waiter alone; a woken waiter that is dropped before it takes it passes the wake on.
static void waiters_wake_one_locked(kg_waiters* w) {
    for (int i = 0; i < w->n; i++) {
        kg_waiter x = w->items[w->head + i];
        if (!x.wait->signaled) {
            waiter_wake_locked(x);
            return;
        }
    }
}
static void waiters_wake_all_locked(kg_waiters* w) {
    for (int i = 0; i < w->n; i++) waiter_wake_locked(w->items[w->head + i]);
}
static int chan_wait_first(kg_chanwait* w) {
    kg_waiters* list = w->recv ? &w->ch->recv_w : &w->ch->send_w;
    return !list->n || list->items[list->head].wait == w;
}
#define CHAN_WAKE_ONE(w) waiters_wake_one_locked(&(w))
#define CHAN_WAKE_ALL(w) waiters_wake_all_locked(&(w))
#else
#define CHAN_WAKE_ONE(w) ((void)0)
#define CHAN_WAKE_ALL(w) ((void)0)
#endif
static kg_chan* chan_ref(kg_chan* c) {
    KG_INC(c->refs);
    return c;
}
static void chan_unref(kg_chan* c) {
    if (KG_DEC(c->refs) > 1) return;
    for (int64_t i = 0; i < c->len; i++) rt_release(c->ring[(c->head + i) % c->slots]);
    free(c->ring);
#ifdef KIGUMI_CAP_TASK_EXECUTOR
    free(c->recv_w.items);
    free(c->send_w.items);
#endif
    free(c);
}
static int chan_grow_locked(kg_chan* c) {
    int64_t slots = c->slots ? c->slots * 2 : 8;
    if (slots > c->cap) slots = c->cap;
    val* ring = malloc((size_t)slots * sizeof(val));
    if (!ring) return 0;
    for (int64_t i = 0; i < c->len; i++) ring[i] = c->ring[(c->head + i) % c->slots];
    free(c->ring);
    c->ring = ring;
    c->head = 0;
    c->slots = slots;
    return 1;
}
// A ring that cannot grow reads as full, so a refused allocation never ends the program in a try function.
static int chan_reserve_locked(kg_chan* c) {
    if (c->receiver_gone) return CHAN_CLOSED;
    if (c->len == c->cap) return CHAN_FULL;
    if (c->len == c->slots && !chan_grow_locked(c)) return CHAN_FULL;
    return CHAN_STORED;
}
// Takes over the reference v holds, in the slot chan_reserve_locked found.
static void chan_put_locked(kg_chan* c, val v) {
    c->ring[(c->head + c->len++) % c->slots] = v;
    CHAN_WAKE_ONE(c->recv_w);
}
static val chan_take_locked(kg_chan* c) {
    val v = c->ring[c->head];
    c->ring[c->head] = NULL;
    c->head = (c->head + 1) % c->slots;
    c->len--;
    CHAN_WAKE_ONE(c->send_w);
    return v;
}
static kg_chan* chan_of(val h) {
    return (kg_chan*)rt_deref(h)->u.op.data;
}
static val rt_channel_open(int64_t capacity) {
    if (capacity < 1 || capacity > CHAN_MAX_CAPACITY) rt_panic("a channel holds at most 1099511627776 values");
    kg_chan* c = calloc(1, sizeof *c);
    if (!c) rt_panic("out of memory");
    c->cap = capacity;
    KG_ASTORE(c->refs, 1);
    return rt_opaque("ChanSender", c);
}
static val rt_channel_receiver(val sender) {
    kg_chan* c = chan_of(sender);
    SCHED_LOCK();
    int taken = c->receiver_taken;
    c->receiver_taken = 1;
    SCHED_UNLOCK();
    if (taken) rt_panic("this channel already has its receiver");
    return rt_opaque("ChanReceiver", chan_ref(c));
}
// The value stays the caller's: a store takes a reference of its own.
static val rt_channel_store(val sender, val v) {
    kg_chan* c = chan_of(sender);
    SCHED_LOCK();
    int outcome = chan_reserve_locked(c);
    if (outcome == CHAN_STORED) chan_put_locked(c, rt_retain(v));
    SCHED_UNLOCK();
    sched_flush();
    return rt_int(outcome, 64);
}
static val chan_result(val value) {
    if (!value) return rt_none();
    val result = rt_variant_try(V_Some, 1, &value);
    if (!result) {
        rt_release(value);
        rt_panic("out of memory");
    }
    return result;
}
static val rt_channel_try_recv(val receiver) {
    kg_chan* c = chan_of(receiver);
    SCHED_LOCK();
    val v = c->len ? chan_take_locked(c) : NULL;
    SCHED_UNLOCK();
    sched_flush();
    return chan_result(v);
}
static void chan_sender_free(kg_chan* c) {
    SCHED_LOCK();
    c->senders_gone = 1;
    CHAN_WAKE_ALL(c->recv_w);
    SCHED_UNLOCK();
    sched_flush();
    chan_unref(c);
}
// After this no store succeeds, so the ring belongs to the drain.
static void chan_receiver_close(kg_chan* c) {
    SCHED_LOCK();
    c->receiver_gone = 1;
    CHAN_WAKE_ALL(c->send_w);
    SCHED_UNLOCK();
    sched_flush();
}
static void chan_receiver_done(kg_chan* c) {
    c->len = 0;
    chan_unref(c);
}
static val chan_wait_new(val handle, val v, int recv) {
    kg_chanwait* w = calloc(1, sizeof *w);
    if (!w) rt_panic("out of memory");
    w->ch = chan_ref(chan_of(handle));
    w->value = v ? rt_retain(v) : NULL;
    w->recv = recv;
    return rt_opaque("ChanWait", w);
}
static val rt_channel_send_wait(val sender, val v) {
    return chan_wait_new(sender, v, 0);
}
static val rt_channel_recv_wait(val receiver) {
    return chan_wait_new(receiver, NULL, 1);
}
#ifdef KIGUMI_CAP_TASK_EXECUTOR
// Registers under the lock a store or a close takes, so neither is missed.
static val poll_chan_wait(kg_chanwait* w) {
    if (!g_cur_task) rt_panic("a channel wait needs a running task");
    kg_chan* c = w->ch;
    SCHED_LOCK();
    w->signaled = 0;
    val value = NULL;
    int ready = 0;
    if (w->recv) {
        if (c->receiver_gone || (!c->len && c->senders_gone)) ready = 1;
        else if (c->len && chan_wait_first(w)) {
            value = chan_take_locked(c);
            ready = 1;
        }
    } else if (c->receiver_gone) {
        value = w->value;
        w->value = NULL;
        ready = 1;
    } else if (chan_wait_first(w) && chan_reserve_locked(c) == CHAN_STORED) {
        chan_put_locked(c, w->value);
        w->value = NULL;
        ready = 1;
    }
    if (ready) {
        waiters_remove_locked(w);
        if (w->recv ? c->len > 0 : !c->receiver_gone && c->len < c->cap)
            waiters_wake_one_locked(w->recv ? &c->recv_w : &c->send_w);
    } else if (!w->registered) waiters_add_locked(w->recv ? &c->recv_w : &c->send_w, g_cur_task, w);
    SCHED_UNLOCK();
    sched_flush();
    return ready ? chan_result(value) : NULL;
}
#endif
static void chan_wait_free(kg_chanwait* w) {
#ifdef KIGUMI_CAP_TASK_EXECUTOR
    SCHED_LOCK();
    int pass_wake = w->signaled || chan_wait_first(w);
    waiters_remove_locked(w);
    if (pass_wake) waiters_wake_one_locked(w->recv ? &w->ch->recv_w : &w->ch->send_w);
    SCHED_UNLOCK();
    sched_flush();
#endif
    rt_release(w->value);
    chan_unref(w->ch);
    free(w);
}
