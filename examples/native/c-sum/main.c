#include <stdio.h>

int main(void) {
    FILE *input = fopen("numbers.txt", "r");
    int left, right;
    if (!input) {
        return 1;
    }
    int parsed = fscanf(input, "%d %d", &left, &right);
    fclose(input);
    if (parsed != 2 || left < -1000000 || left > 1000000 ||
        right < -1000000 || right > 1000000) {
        return 2;
    }
    FILE *output = fopen("/output/sum.txt", "w");
    if (!output) {
        return 3;
    }
    printf("%d\n", left + right);
    fprintf(output, "%d\n", left + right);
    return fclose(output) == 0 ? 0 : 4;
}
