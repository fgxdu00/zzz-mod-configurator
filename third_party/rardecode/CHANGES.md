A copy of github.com/nwaples/rardecode/v2 v2.4.6 (BSD licence, see LICENSE) without its test data.

One fix in decode_reader.go: a filter that was read while the block of an earlier filter was only
partly taken from the window got a wrong offset. Large RAR5 archives with many textures then failed
with "invalid filter". See taken_test.go.
