/* Runs every test in TEST_LIST and prints a summary. Usage:
 *   unit_tests            run all
 *   unit_tests SUBSTRING  run tests whose name contains SUBSTRING */
#include <string.h>

#include "test.h"

int test_failures;

typedef struct {
    const char *name;
    void (*fn)(void);
} test_case;

#define ENTRY(name) { #name, test_##name },
static const test_case tests[] = { TEST_LIST(ENTRY) };
#undef ENTRY

int main(int argc, char **argv)
{
    const char *filter = argc > 1 ? argv[1] : NULL;
    int ran = 0, failed = 0;
    for (size_t i = 0; i < sizeof tests / sizeof tests[0]; i++) {
        if (filter && !strstr(tests[i].name, filter))
            continue;
        int before = test_failures;
        tests[i].fn();
        int ok = test_failures == before;
        printf("  %s  %s\n", ok ? "ok  " : "FAIL", tests[i].name);
        ran++;
        failed += !ok;
    }
    printf("%d tests, %d passed, %d failed\n", ran, ran - failed, failed);
    return failed ? 1 : 0;
}
