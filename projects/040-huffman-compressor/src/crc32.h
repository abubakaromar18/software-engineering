/* crc32.h — CRC-32 (IEEE 802.3, reflected polynomial 0xEDB88320), as used
 * by zlib, gzip and PNG. Start with crc = 0 and feed chunks in order. */
#ifndef CRC32_H
#define CRC32_H

#include <stddef.h>
#include <stdint.h>

uint32_t crc32_update(uint32_t crc, const void *data, size_t len);

#endif /* CRC32_H */
