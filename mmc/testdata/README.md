Synthetic, gzip-compressed 8192-sector UDF data volumes. Built with
mkudffs --new-file -b 2048 -m dvdram -r REV --label=OTHER IMAGE 8192
and populated through Linux UDF on a private loop mount. old.txt contains
“before”. 数据/payload is 43 zero sectors followed by ASCII KEEP.
No user files or physical media were used.
