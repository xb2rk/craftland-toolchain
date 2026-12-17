# patchmod

Unit riêng cho công cụ mod/patch (ngoài compiler/ASAR), bổ sung khi có yêu cầu cụ thể.

- **Trạng thái:** chưa bắt đầu.
- **Nguyên tắc:** toolchain/build/test/release riêng, không trộn với `asar/` hay `compiler/`; boundary qua artifact/manifest.
- Khi bắt đầu: ghi rõ phạm vi, ngôn ngữ chọn (ưu tiên tái sử dụng Go hoặc Node/TS tùy môi trường chạy), test và gate vào plan/memory.
