# Runs longer than nine characters are corrupted

`Encode` writes the length of a run as a decimal number, so twelve `a`s
become `12a`. `Decode` reads one digit per count, so `Decode(Encode(s))`
fails or returns the wrong text for any run longer than nine.

The format has one digit per count. Keep it that way: a run longer than nine
must be written as several runs of at most nine, so twelve `a`s encode as
`9a3a`. `Decode` already accepts that.

Text that contains digits, such as `"1112"`, must still round-trip.
