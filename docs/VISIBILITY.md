# 模型 × 榜 可见性矩阵 / Model-by-board visibility

> 由 `realplan-rs visibility-matrix --write-docs` 生成，请勿手改。
> 生成时间：2026-12-25 10:43 +08:00；数据：`web/public/data/site.json`（generatedAt=2026-12-25）。
> 口径：mappings 与 configurations 的 join 与 `web/src/loadData.ts` 的 `unpackData()` 完全一致；可见性判据与 `web/src/domain.ts` 一致。

## 1. 榜覆盖统计

| 榜 | 名称 | 快照 | 配置数 | 映射数 | 有分模型 | 最高分 |
| --- | --- | --- | ---: | ---: | ---: | --- |
| `singularity_index` | Singularity Index (ECI-weighted) | 2026-12-24 | 85 | 528 | 85 | 175.83 · `claude-opus-5.6` |
| `aa_intelligence_index` | Artificial Analysis Intelligence Index v5.1.1 | 2026-12-25 | 102 | 737 | 35 | 65.2297 · `claude-opus-5.6` |
| `arena_agent_mode` | Agent Arena · Overall (Ranking / Pareto) | 2026-11-12 | 54 | 373 | 46 | 30.48 · `claude-fable-5.2` |

## 2. 全模型 × 榜 可见性总表

`✓` = 该榜有分数（该榜 pareto / 前沿 / 表格可见）；`—` = 无分数 → 该榜图不显示。

| 模型 | `singularity_index` | `aa_intelligence_index` | `arena_agent_mode` | 有分榜数 |
| --- | :-: | :-: | :-: | ---: |
| `amazon-ergo` | ✓ | — | — | 1 |
| `claude-fable-5` | ✓ | — | ✓ | 2 |
| `claude-fable-5.1` | ✓ | — | ✓ | 2 |
| `claude-fable-5.2` | ✓ | ✓ | ✓ | 3 |
| `claude-haiku-5.5` | ✓ | ✓ | ✓ | 3 |
| `claude-opus-4.8` | ✓ | — | — | 1 |
| `claude-opus-5` | ✓ | — | ✓ | 2 |
| `claude-opus-5.5` | ✓ | ✓ | ✓ | 3 |
| `claude-opus-5.6` | ✓ | ✓ | — | 2 |
| `claude-sonnet-5` | ✓ | — | ✓ | 2 |
| `claude-sonnet-5.5` | ✓ | ✓ | ✓ | 3 |
| `claude-sonnet-5.6` | ✓ | ✓ | — | 2 |
| `composer-2.5` | — | — | — | 0 |
| `deepseek-v4-flash` | ✓ | — | — | 1 |
| `deepseek-v4-flash-fast` | — | — | — | 0 |
| `deepseek-v4-flash-vision-exp` | ✓ | — | — | 1 |
| `deepseek-v4-pro` | ✓ | — | — | 1 |
| `deepseek-v4.1-flash-1017` | ✓ | ✓ | ✓ | 3 |
| `deepseek-v4.1-flash-1214` | ✓ | ✓ | — | 2 |
| `deepseek-v4.1-flash-eco` | — | — | — | 0 |
| `deepseek-v4.1-flash-eco-1214` | — | — | — | 0 |
| `deepseek-v4.1-flash-fast` | — | — | — | 0 |
| `gemini-3.6-flash` | ✓ | — | — | 1 |
| `gemini-3.7-flash` | ✓ | — | ✓ | 2 |
| `gemini-3.8-flash` | ✓ | — | ✓ | 2 |
| `gemini-4-argon` | ✓ | — | ✓ | 2 |
| `gemini-4-carbon` | ✓ | ✓ | ✓ | 3 |
| `gemini-4-hydrogen` | ✓ | ✓ | ✓ | 3 |
| `gemini-4-neon` | ✓ | ✓ | — | 2 |
| `gemini-helium` | ✓ | ✓ | — | 2 |
| `glm-5` | ✓ | — | — | 1 |
| `glm-5.1` | ✓ | — | — | 1 |
| `glm-5.2` | ✓ | — | ✓ | 2 |
| `glm-5.2-fast` | — | — | — | 0 |
| `glm-5.3` | ✓ | — | ✓ | 2 |
| `glm-5.3-flash` | ✓ | ✓ | ✓ | 3 |
| `glm-5.3-flashx` | — | — | — | 0 |
| `glm-5.4` | ✓ | ✓ | — | 2 |
| `gpt-5.5` | ✓ | — | — | 1 |
| `gpt-5.6-luna` | ✓ | — | — | 1 |
| `gpt-5.6-sol` | ✓ | — | ✓ | 2 |
| `gpt-5.6-terra` | ✓ | — | ✓ | 2 |
| `gpt-6-astra` | ✓ | — | ✓ | 2 |
| `gpt-6-luna` | ✓ | ✓ | ✓ | 3 |
| `gpt-6-sol` | ✓ | — | ✓ | 2 |
| `gpt-6.1-sol` | ✓ | — | ✓ | 2 |
| `gpt-6.1-terra` | ✓ | ✓ | ✓ | 3 |
| `gpt-6.2-astra` | ✓ | — | — | 1 |
| `gpt-6.2-sol` | ✓ | ✓ | — | 2 |
| `gpt-6.3-astra` | ✓ | ✓ | — | 2 |
| `grok-4.5` | ✓ | — | — | 1 |
| `grok-4.6` | ✓ | — | ✓ | 2 |
| `grok-4.7` | ✓ | ✓ | ✓ | 3 |
| `hy3` | ✓ | — | ✓ | 2 |
| `hy4` | ✓ | ✓ | — | 2 |
| `hy4-flash` | ✓ | ✓ | — | 2 |
| `hy4-preview` | ✓ | — | ✓ | 2 |
| `inkling` | ✓ | — | ✓ | 2 |
| `inkling-small` | ✓ | — | ✓ | 2 |
| `kimi-k2.5` | ✓ | — | — | 1 |
| `kimi-k2.6` | ✓ | — | — | 1 |
| `kimi-k2.7-code` | ✓ | — | — | 1 |
| `kimi-k2.7-code-highspeed` | — | — | — | 0 |
| `kimi-k3` | ✓ | — | ✓ | 2 |
| `kimi-k3.1-pro` | ✓ | ✓ | ✓ | 3 |
| `kimi-k3.2-flash` | ✓ | ✓ | — | 2 |
| `longcat-2.0` | — | — | — | 0 |
| `longcat-2.5` | — | — | — | 0 |
| `mimo-v2.5` | ✓ | — | — | 1 |
| `mimo-v2.5-pro` | ✓ | — | — | 1 |
| `mimo-v2.6-flash` | ✓ | — | ✓ | 2 |
| `mimo-v2.6-pro` | ✓ | ✓ | ✓ | 3 |
| `mimo-v2.6-pro-ultraspeed` | — | — | — | 0 |
| `minimax-m2.5` | ✓ | — | — | 1 |
| `minimax-m2.7` | ✓ | — | — | 1 |
| `minimax-m3` | ✓ | — | ✓ | 2 |
| `minimax-m3.1-flash` | ✓ | — | — | 1 |
| `minimax-m3.1-flash-preview` | — | — | ✓ | 1 |
| `minimax-m4` | ✓ | ✓ | — | 2 |
| `mistral-5-flash` | ✓ | ✓ | — | 2 |
| `mistral-5-nano` | ✓ | ✓ | — | 2 |
| `mistral-large-4` | ✓ | ✓ | ✓ | 3 |
| `mistral-medium-3.5` | ✓ | — | ✓ | 2 |
| `muse-ember-1.1` | ✓ | ✓ | — | 2 |
| `muse-spark-1.2` | ✓ | — | ✓ | 2 |
| `muse-spark-1.2-contributor` | — | — | — | 0 |
| `muse-spark-1.3` | ✓ | — | ✓ | 2 |
| `muse-spark-1.3-contributor` | — | — | — | 0 |
| `muse-wonder` | ✓ | ✓ | — | 2 |
| `nemotron-3-ultra` | ✓ | — | ✓ | 2 |
| `qwen3.6-max-preview` | — | — | — | 0 |
| `qwen3.6-plus` | ✓ | — | — | 1 |
| `qwen3.7-flash` | — | — | — | 0 |
| `qwen3.7-max` | ✓ | — | ✓ | 2 |
| `qwen3.7-plus` | ✓ | — | ✓ | 2 |
| `qwen3.8-27b` | ✓ | — | ✓ | 2 |
| `qwen3.8-27b-dflash-5090` | — | ✓ | — | 1 |
| `qwen3.8-27b-hyperqwen-3090` | — | ✓ | — | 1 |
| `qwen3.8-27b-rtx-pro-6000` | — | ✓ | — | 1 |
| `qwen3.8-flash` | ✓ | — | ✓ | 2 |
| `qwen3.8-max` | ✓ | — | ✓ | 2 |
| `qwen3.8-max-0902` | — | — | — | 0 |
| `qwen3.8-omni-flash` | — | — | — | 0 |
| `qwen4-max` | ✓ | ✓ | — | 2 |
| `step-3.5-flash` | — | — | — | 0 |
| `step-3.7-flash` | ✓ | — | — | 1 |
| `step-5` | ✓ | ✓ | — | 2 |
| `swe-2` | — | — | — | 0 |

## 3. 无分也能看到的位置

- **真实单价轴**（默认 X）：`real_usd_per_mtok`，任何点都能画，不需要榜分数。
- **月额度视图**：需要 `monthly_yi`（订阅点），同样不需要榜分数。
- **完整数据表**：该榜无分的点仍会列出，只是分数列为空。
- 反面：**能力图 / 前沿图**（Y 轴是榜分数）与 **按榜排序** 只对「该榜有分」的模型有效；`任务用时` 轴需要映射配置的 `response_time_seconds`，`每任务成本` 轴需要 `median_cost_usd_per_task`（缺失时走 `MEDIAN_AA_TASK_MTOK × 真实单价` 常数回退）。

## 4. 常见误判（2026-10-08 真实案例）

### 案例 1：「榜单没看到 claude-haiku-5.5」

`claude-haiku-5.5` 只在 **3/3** 个榜有分：`aa_intelligence_index`、`arena_agent_mode`、`singularity_index`；其余 0 个榜没有它的配置映射，所以切到那些榜时图里看不到它——不是数据缺失，也不是过滤问题。

### 案例 2：「任务用时轴没有 Haiku」

`claude-haiku-5.5` 的 84 条映射配置全部没有 `response_time_seconds`（榜单未发布响应时间/速度档），因此「任务用时」轴上没有任何一行可画；切回「真实单价」轴即可看到（该轴不需要榜分数）。

## 5. 自查命令

```sh
/usr/local/bin/realplan-rs visibility-matrix --model claude-haiku-5.5
/usr/local/bin/realplan-rs visibility-matrix            # 全量矩阵
/usr/local/bin/realplan-rs visibility-matrix --write-docs  # 重新生成本文件
```

不用脚本时，可直接查 join 后的配置：

```sh
node -e "const d=require('./web/public/data/site.json');const c=Object.fromEntries(d.configurations.map(x=>[x.configuration_id,x]));console.log([...new Set(d.mappings.filter(m=>c[m.configuration_id].model==='claude-haiku-5.5'&&c[m.configuration_id].score!=null).map(m=>c[m.configuration_id].board))].sort())"
```

（当前快照：108 个模型 / 3 个榜 / 1638 条映射；其中 19 个模型在所有榜均无分。）
