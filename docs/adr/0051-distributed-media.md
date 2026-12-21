# 0051 · Distributed media processing

Accepted for Prototype 3 Phase 64. Extends [0050](0050-distributed-application-graphs.md), [0035](0035-video-adapter.md) and [0020](0020-execution-consistency.md).

## Video

A matching approval on the controller and each participating worker binds the source digest, FFmpeg image and version, operation, resource limits and the optional `distributed` permission. The old approval hash stays valid when the permission is omitted. Only resize and compression have this permission. The controller's bounded MP4 sample table inspection is a planning hint. Workers independently verify the source bytes and validate decoded codecs, dimensions, frame count and timestamps inside the approved container.

Migration 035 allows the video graph kind. A source task covers a half-open range of decoded frames. All ranges together cover the exact source frame sequence. Each independently encodes a video-only MP4 with closed segment starts, a consistent time base and the same CPU encoder settings. The assembly task starts after every unique predecessor commits its receipt and staged artifact. It retrieves only those predecessors by ordinal through the existing mTLS input stream. Dataset and legacy video tasks cannot request predecessors. Both the server and the sandbox validate media across the dependency boundary.

The sandbox remuxes the segments in ordinal order with explicit durations and stream-copies audio once from the source. This avoids independently encoded audio padding at seams. Final validation checks frame count and cadence, decoded playback, dimensions, audio timing and the byte digest. PostgreSQL validates the role and receipt at publication and reuses lease fencing for reassignment. Partial segment computation restarts from the immutable source. Committed segments are independent of the failed worker. [FFmpeg concat demuxer](https://ffmpeg.org/ffmpeg-formats.html#concat)

The whole-file path remains the default. Auto planning uses currently eligible workers, measured transfer rate and latency where available, and bounded cost estimates. Unknown or unsuitable sample tables, unavailable or slow peers and large replicated transfers select one task. To support measurement, operators can request two parallel segments subject to worker eligibility and media size and shape checks. Every segment currently stages the full approved MP4 so that inter-frame dependencies can be decoded safely at arbitrary frame boundaries. This increases transfer and decode costs. Decoder validation can still reject a source that passed sample table inspection. Operators can submit it through the whole-file path when it meets the existing adapter limits.

## Images

Image collections already have independently executable transforms. The adaptive profile groups small resizes into bounded partitions with a checkpoint at each complete image. Workers continue to launch the existing dataset image with one complete image at a time. Larger resizes, format conversion, compression and grayscale use independent one-image partitions to stay within receipt and sandbox limits. Partition and image order are bound to the original file-name order. The final ZIP uses deterministic entries and includes each committed image once.
