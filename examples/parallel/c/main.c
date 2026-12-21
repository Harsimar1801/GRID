#include <stdio.h>
#include <stdlib.h>

int main(void) {
    const char *parameter = getenv("GRID_TASK_PARAMETER");
    const char *parents = getenv("GRID_TASK_PARENTS");
    if (!parameter || !parents) return 1;
    long long value = strtoll(parameter, NULL, 10);
    long long result = value * value;
    while (*parents) {
        char *end;
        result += strtoll(parents, &end, 10);
        if (*end == '\0') break;
        if (end == parents || *end != ',') return 1;
        parents = end + 1;
    }
    printf("%lld\n", result);
    return 0;
}
