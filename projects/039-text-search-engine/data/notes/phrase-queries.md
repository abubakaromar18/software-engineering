# Phrase Queries

A phrase query such as "inverted index" only matches documents where the
words are adjacent. The engine intersects the posting lists, then compares
positions: for every position p of the first word, the second word must be
at position p + 1. Stopwords removed by the analyzer still take up a position,
so "university of chicago" matches correctly.
