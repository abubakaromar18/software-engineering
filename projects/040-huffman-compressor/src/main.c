/*
 * main.c — the `huff` command-line tool, a thin shell around libhuff.
 *
 *   huff compress   [-v] [-f] [INPUT [OUTPUT]]
 *   huff decompress [-v] [-f] [INPUT [OUTPUT]]
 *   huff codes      [INPUT]
 *
 * INPUT and OUTPUT default to stdin/stdout ("-" also means the standard
 * stream). Exit status: 0 success, 1 runtime error, 2 usage error.
 */
#define _POSIX_C_SOURCE 200809L /* isatty, fileno, getopt */

#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#include "huff.h"

enum { EXIT_USAGE = 2 };

typedef enum { CMD_COMPRESS, CMD_DECOMPRESS, CMD_CODES } command;

typedef struct {
    command cmd;
    int verbose;           /* -v: print statistics to stderr          */
    int force;             /* -f: overwrite OUTPUT / write to a tty   */
    const char *input;     /* NULL = stdin                            */
    const char *output;    /* NULL = stdout                           */
} options;

static void usage(FILE *to)
{
    fputs("usage: huff compress   [-v] [-f] [INPUT [OUTPUT]]\n"
          "       huff decompress [-v] [-f] [INPUT [OUTPUT]]\n"
          "       huff codes      [INPUT]\n"
          "\n"
          "Static canonical-Huffman compressor. INPUT/OUTPUT default to\n"
          "stdin/stdout; '-' also selects the standard stream.\n"
          "  -v  print compression statistics to stderr\n"
          "  -f  overwrite an existing OUTPUT, allow binary output to a tty\n"
          "  -h  show this help\n"
          "Aliases: c = compress, d = decompress.\n", to);
}

static int parse_command(const char *word, command *cmd)
{
    static const struct { const char *name; command cmd; } table[] = {
        { "compress", CMD_COMPRESS },     { "c", CMD_COMPRESS },
        { "decompress", CMD_DECOMPRESS }, { "d", CMD_DECOMPRESS },
        { "codes", CMD_CODES },
    };
    for (size_t i = 0; i < sizeof table / sizeof table[0]; i++)
        if (strcmp(word, table[i].name) == 0) {
            *cmd = table[i].cmd;
            return 0;
        }
    return -1;
}

static const char *path_or_null(const char *p)
{
    return (p && strcmp(p, "-") != 0) ? p : NULL;
}

/* Returns 0 on success, 1 for --help, -1 on a usage error. */
static int parse_args(int argc, char **argv, options *o)
{
    memset(o, 0, sizeof *o);
    if (argc < 2) {
        fprintf(stderr, "huff: missing command\n");
        return -1;
    }
    if (strcmp(argv[1], "-h") == 0 || strcmp(argv[1], "--help") == 0)
        return 1;
    if (parse_command(argv[1], &o->cmd) != 0) {
        fprintf(stderr, "huff: unknown command '%s'\n", argv[1]);
        return -1;
    }

    int opt;
    optind = 2;
    while ((opt = getopt(argc, argv, "vfh")) != -1) {
        switch (opt) {
        case 'v': o->verbose = 1; break;
        case 'f': o->force = 1; break;
        case 'h': return 1;
        default:  return -1;
        }
    }
    int max_operands = o->cmd == CMD_CODES ? 1 : 2;
    int operands = argc - optind;
    if (operands > max_operands) {
        fprintf(stderr, "huff: too many arguments\n");
        return -1;
    }
    o->input = operands > 0 ? path_or_null(argv[optind]) : NULL;
    o->output = operands > 1 ? path_or_null(argv[optind + 1]) : NULL;
    return 0;
}

/* Compression reads its input twice. A pipe cannot be rewound, so spool
 * it into an anonymous temporary file first. */
static FILE *make_seekable(FILE *in)
{
    if (fseek(in, 0, SEEK_CUR) == 0)
        return in;
    FILE *tmp = tmpfile();
    if (!tmp)
        return NULL;
    char buf[16384];
    size_t n;
    while ((n = fread(buf, 1, sizeof buf, in)) > 0)
        if (fwrite(buf, 1, n, tmp) != n)
            break;
    if (ferror(in) || ferror(tmp) || fseek(tmp, 0, SEEK_SET) != 0) {
        fclose(tmp);
        return NULL;
    }
    return tmp;
}

static void print_stats(const options *o, const huff_stats *s)
{
    const char *verb = o->cmd == CMD_COMPRESS ? "compressed" : "decompressed";
    double ratio = s->original_bytes
        ? 100.0 * (double)s->compressed_bytes / (double)s->original_bytes : 0.0;
    double bps = s->original_bytes
        ? (double)s->payload_bits / (double)s->original_bytes : 0.0;
    fprintf(stderr,
            "huff: %s %llu -> %llu bytes (%.1f%% of original)\n"
            "      %u distinct symbols, longest code %u bits, "
            "%.3f bits/symbol, header %llu bytes\n",
            verb,
            (unsigned long long)(o->cmd == CMD_COMPRESS ? s->original_bytes : s->compressed_bytes),
            (unsigned long long)(o->cmd == CMD_COMPRESS ? s->compressed_bytes : s->original_bytes),
            ratio, s->distinct_symbols, s->max_code_len, bps,
            (unsigned long long)s->header_bytes);
}

static void print_codes(const huff_table *t)
{
    printf("%-6s %-5s %12s %4s  %s\n", "byte", "char", "count", "bits", "code");
    for (unsigned s = 0; s < HUFF_SYMBOLS; s++) {
        if (t->len[s] == 0)
            continue;
        char shown[8];
        if (s >= 0x20 && s < 0x7f)
            snprintf(shown, sizeof shown, "'%c'", (char)s);
        else
            snprintf(shown, sizeof shown, "\\x%02x", s);
        printf("0x%02x   %-5s %12llu %4u  ", s, shown,
               (unsigned long long)t->freq[s], t->len[s]);
        for (int b = t->len[s] - 1; b >= 0; b--)
            putchar((t->code[s] >> b) & 1u ? '1' : '0');
        putchar('\n');
    }
}

static int run_codes(const options *o)
{
    FILE *in = o->input ? fopen(o->input, "rb") : stdin;
    if (!in) {
        fprintf(stderr, "huff: %s: %s\n", o->input, strerror(errno));
        return EXIT_FAILURE;
    }
    huff_table t;
    huff_status st = huff_analyze(in, &t);
    if (in != stdin)
        fclose(in);
    if (st != HUFF_OK) {
        fprintf(stderr, "huff: %s\n", huff_strerror(st));
        return EXIT_FAILURE;
    }
    print_codes(&t);
    return EXIT_SUCCESS;
}

static int run_transform(const options *o)
{
    FILE *in = o->input ? fopen(o->input, "rb") : stdin;
    if (!in) {
        fprintf(stderr, "huff: %s: %s\n", o->input, strerror(errno));
        return EXIT_FAILURE;
    }
    if (o->cmd == CMD_COMPRESS && !o->output && !o->force && isatty(fileno(stdout))) {
        fprintf(stderr, "huff: refusing to write compressed data to a terminal (use -f)\n");
        if (in != stdin)
            fclose(in);
        return EXIT_FAILURE;
    }

    /* "wbx" fails if the file exists, so we never clobber data by accident. */
    FILE *out = stdout;
    if (o->output) {
        out = fopen(o->output, o->force ? "wb" : "wbx");
        if (!out) {
            fprintf(stderr, "huff: %s: %s%s\n", o->output, strerror(errno),
                    errno == EEXIST ? " (use -f to overwrite)" : "");
            if (in != stdin)
                fclose(in);
            return EXIT_FAILURE;
        }
    }

    huff_stats stats;
    huff_status st;
    if (o->cmd == CMD_COMPRESS) {
        FILE *src = make_seekable(in);
        st = src ? huff_compress(src, out, &stats) : HUFF_E_IO;
        if (src && src != in)
            fclose(src);
    } else {
        st = huff_decompress(in, out, &stats);
    }

    if (in != stdin)
        fclose(in);
    if (out != stdout && fclose(out) != 0 && st == HUFF_OK)
        st = HUFF_E_IO;

    if (st != HUFF_OK) {
        fprintf(stderr, "huff: %s: %s\n", o->input ? o->input : "<stdin>",
                huff_strerror(st));
        if (o->output)
            remove(o->output);          /* never leave a half-written file */
        return EXIT_FAILURE;
    }
    if (o->verbose)
        print_stats(o, &stats);
    return EXIT_SUCCESS;
}

int main(int argc, char **argv)
{
    options o;
    int rc = parse_args(argc, argv, &o);
    if (rc != 0) {
        usage(rc > 0 ? stdout : stderr);
        return rc > 0 ? EXIT_SUCCESS : EXIT_USAGE;
    }
    return o.cmd == CMD_CODES ? run_codes(&o) : run_transform(&o);
}
