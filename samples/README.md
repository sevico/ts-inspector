# 测试样片

`segment_00.ts` 与 `segment_01.ts` 各为约 6 秒的合成素材。视频是早期项目开发时生成的 960 × 540、25 fps 测试图形，音频是 48 kHz 单声道、440 Hz 正弦波。原始样片曾用 FFmpeg 的 `testsrc2` 和 `sine` 生成。这些已生成的文件随项目按根目录的 MIT 许可证分发，候选构建和验收直接使用样片的现有字节。

- `sample.m3u8` 引用两个连续切片。
- `timestamps-discontinuity.m3u8` 重复引用首个切片，在第二次引用前声明断点。
- 便携包中的 `segment_diagnostic.ts` 从首个切片去掉一个 TS 包，再设置一个 TEI 标志。
- 便携包中的 `segments_clock_reset.ts` 直接拼接两份首个切片，供检查未声明的时间戳回退。
