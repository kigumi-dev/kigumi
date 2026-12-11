#include <stdbool.h>

typedef struct Flags {
    bool ready;
    int count;
    bool done;
} Flags;

bool cheaderb_not(bool x);
Flags cheaderb_make(bool ready, bool done);
int cheaderb_sum(Flags f);
