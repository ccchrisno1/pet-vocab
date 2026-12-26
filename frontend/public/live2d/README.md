# Live2D 演示模型与替换说明

## 当前演示模型

当前使用 Live2D 官方的 **Haru** 示例模型，来自仓库：

- 仓库：<https://github.com/Live2D/CubismWebSamples>
- 目录：`Samples/Resources/Haru`
- 固定提交：`b1de66b0b1f1cb881d95fb6158622aeb6a2827bd`

模型文件位于 `frontend/public/live2d/Haru/`，运行时文件位于 `frontend/public/vendor/live2d/`。
`CubismWebSamples-LICENSE.md` 和 `CubismWebSamples-NOTICE.md` 是官方仓库随附的许可与声明文件。

Haru 属于 Live2D 免费提供的示例素材，使用前需确认并遵守：

- [Free Material License Agreement](https://www.live2d.com/eula/live2d-free-material-license-agreement_en.html)
- [Live2D Sample Model Terms](https://www.live2d.com/eula/live2d-sample-model-terms_en.html)
- [Live2D Cubism SDK Release License](https://www.live2d.com/en/download/cubism-sdk/release-license/)（符合条件的企业用户）

如需商用或公开发布，请按 Live2D 官方最新条款确认授权范围。

## 如何替换成自己的模型

1. 准备一个 **Cubism 3 / 4 导出的模型**（目录内有 `xxx.model3.json`、`xxx.moc3`、贴图、表情、动作、物理等文件）。
2. 把整个模型目录放到 `frontend/public/live2d/你的模型名/`，不要只复制 `.moc3` 文件。
3. 打开 `frontend/src/pet/App.vue`，把 `LIVE2D_MODEL_URL` 改成新的入口路径，例如：

   ```js
   const LIVE2D_MODEL_URL = '/live2d/你的模型名/你的模型名.model3.json';
   ```

4. 打开新模型的 `xxx.model3.json`，查看：
   - `FileReferences.Expressions` 里的 `Name`：表情名
   - `FileReferences.Motions` 里的键名：动作组名

   在 `frontend/src/pet/App.vue` 中修改 `LIVE2D_EXPRESSIONS` 和 `applyLive2DState()` 里的 `expression(...)` / `motion(...)` 名称。新模型没有某个动作时可以先不调用它。
5. 如果新模型的宽高比例不同，调整：
   - `frontend/src/pet/pet.css` 的 `.pet` 宽度和高度
   - `app.go` 的 `idleWindowHeight`（必要时也调 `idleWindowWidth`）
   - `internal/platform/dock_geometry_windows.go` 中 `effectivePetRect` 的兜底矩形
6. 把新模型的许可文件放进 `frontend/public/live2d/`，并替换或补充本目录中的说明。

> 当前接入的是 Cubism 3 / 4 运行时（`cubism4.min.js`）。旧版 Cubism 2 的 `.model.json` 模型不能直接用这一套加载；如果想兼容 Cubism 2，需要额外引入 `cubism2.min.js` 和 `live2d.min.js`。

## 当前状态映射

| 宠物状态 | 表情 | 动作组 |
|---|---|---|
| `idle` | `F01` | `Idle` |
| `excited` | `F06` | `TapBody` |
| `happy` | `F05` | `TapBody` |
| `sad` | `F04` | 保持当前动作 |

这些对应关系都在 `frontend/src/pet/App.vue` 的 `LIVE2D_EXPRESSIONS` 和 `applyLive2DState()` 中，可按新模型自由调整。
