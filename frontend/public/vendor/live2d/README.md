# Live2D Web 运行时（本地依赖）

这些文件随项目一起打包，运行时不需要联网。

| 文件 | 版本 | 来源 | 许可 |
|---|---|---|---|
| `pixi.min.js` | PixiJS 6.5.10 | <https://www.npmjs.com/package/pixi.js/v/6.5.10> | MIT（见 `LICENSE-pixi.txt`） |
| `cubism4.min.js` | pixi-live2d-display 0.4.0 | <https://www.npmjs.com/package/pixi-live2d-display/v/0.4.0> | MIT（见 `LICENSE-pixi-live2d-display.txt`） |
| `live2dcubismcore.min.js` | Live2D Cubism Core for Web | <https://cubism.live2d.com/sdk-web/cubismcore/live2dcubismcore.min.js> | Live2D 专有软件许可，见文件头及 Live2D 官方协议 |

加载顺序必须是：`pixi.min.js` → `live2dcubismcore.min.js` → `cubism4.min.js` → Vue 桌宠入口（`frontend/src/pet/main.js`，由 Vite 打包）。

- Live2D Cubism Core：<https://www.live2d.com/en/sdk/download/web/>
- Live2D Cubism Core 许可协议：<https://www.live2d.com/eula/live2d-proprietary-software-license-agreement_en.html>
