Runs multilingual-e5-small in pure Go. The code comes from [rembed](https://github.com/rostamlabs/rembed) v0.3.0, under the Apache License 2.0 in `LICENSE`, and is maintained here.

Changes:

- Only what multilingual-e5-small needs is left: BERT, the SentencePiece tokenizer and the float32 kernels. Other architectures and tokenizers, int8 and downloads are gone, and `model.go`, `weights.go` and `rembed.go` are rewritten around that.
- The table of token embeddings, 384 of the model's 470 MB, stays in the file, and the rows a text needs are read from there. What has to stay in memory is about 120 MB in place of 490 MB.
