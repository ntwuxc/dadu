/**
 * 本地执行器的地址**唯一来源**（参照 tianji ADR-0006 §2）。
 *
 * ★ 必须是字面量 `127.0.0.1`，绝不可写成 LAN IP 或 `localhost`：
 *   1. W3C 把 `127.0.0.0/8` 与 `localhost` 归为「潜在可信源」，HTTPS 页面请求
 *      `http://127.0.0.1:7655` 不构成混合内容；换成 LAN IP 该豁免立即失效。
 *   2. `localhost` 有 IPv4/IPv6 歧义，可能解析到 `::1` 而连不上按
 *      `--ip=127.0.0.1` 启动的 Jupyter。
 *
 * 全项目只有本文件出现这个地址字面量；其它地方一律 import 常量或注入 baseUrl。
 */
export const LOCAL_JUPYTER_BASE_URL = 'http://127.0.0.1:7655'

/** 供 UI 展示的地址标签（"请启动本地 Jupyter"提示用）。 */
export const LOCAL_JUPYTER_ORIGIN_LABEL = '127.0.0.1:7655'