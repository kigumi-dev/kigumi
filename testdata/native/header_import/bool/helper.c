#include "flags.h"

bool cheaderb_not(bool x) { return !x; }

Flags cheaderb_make(bool ready, bool done) {
    Flags f = {ready, 3, done};
    return f;
}

int cheaderb_sum(Flags f) { return (f.ready ? 1 : 0) + f.count + (f.done ? 10 : 0); }
