# 赛博微虫志 / Cyber Insect Almanac (`insect_micro`)

> 官方免费示例资料片（`CC-BY-4.0`），用于演示 Nyxo 的热插拔主题 DLC 机制 (`dlc-manifest.json`) 与「成长皮肤 (`progression_theme`)」扩展能力。

## 收录内容

| 物种 Slug | 名称 | 属性 | 生态移动 | 阶段数 |
| :--- | :--- | :--- | :--- | :---: |
| `prism_mantis` | 晶刃螳 (PrismMantis) | 草 / Grass | 地面漫步 (`walker`) | 2 |
| `neon_scarab` | 霓甲虫 (NeonScarab) | 电 / Volt | 低空盘旋 (`flier`) | 2 |

### 蜕变羽化成长皮肤 (`progression_theme: metamorphosis`)
仅作用于视觉展示层（CLI `nyxo stats` / `nyxo atlas` 与 `Nyxo.app` 菜单栏），**完全不改动底层 XP 公式与玩家存档**：

- `Lv.1–4`: 卵化期 (`Eggling`)
- `Lv.5–11`: 若虫期 (`Nymph`)
- `Lv.12–24`: 蜕壳期 (`Molt`)
- `Lv.25–39`: 羽化期 (`Imago`)
- `Lv.40+`: 晶皇期 (`Apex Imago`)

## 安装与体验

```bash
# 方式 1：直接从源码目录安装
nyxo dlc install ./examples/dlc/insect_micro

# 方式 2：打包为可分发的 .nyxodlc.zip 后再安装
nyxo dlc pack ./examples/dlc/insect_micro --out insect_micro-1.0.0.nyxodlc.zip
nyxo dlc install ./insect_micro-1.0.0.nyxodlc.zip

# 查看资料片与专属图鉴
nyxo dlc list
nyxo atlas --dlc insect_micro

# 切换为微虫伴侣并查看蜕变皮肤效果
nyxo lock --species prism_mantis --select
nyxo stats

# 自由切换全局成长皮肤（auto = 跟随 DLC 物种，default = 恢复经典 Lv.1–50）
nyxo config set progression_theme insect_micro
nyxo config set progression_theme auto

# 停用或卸载（绝对不删减已积累的等级与 XP）
nyxo dlc disable insect_micro
nyxo dlc enable insect_micro
nyxo dlc remove insect_micro
```

## 许可说明

本示例资料片内的所有像素图鉴包与清单文件均采用 **[CC-BY-4.0](https://creativecommons.org/licenses/by/4.0/)** 许可开源，供社区创作者作为编写自有资料片的参考模板。
