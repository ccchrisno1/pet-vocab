const MODEL_URL = '/live2d/Haru/Haru.model3.json'
const EXPRESSIONS = {
  idle: 'F01',
  excited: 'F06',
  happy: 'F05',
  sad: 'F04',
  sleep: 'F05',
}
const MOTIONS = {
  idle: 'Idle',
  excited: 'TapBody',
  happy: 'TapBody',
  sleep: 'TapBody',
}

/**
 * createAvatar 初始化 Live2D 桌宠。
 * canvas 为渲染画布，host 提供可用尺寸；成功返回 { setState, destroy }，不可用时返回 null。
 */
export async function createAvatar({ canvas, host }) {
  const pixi = window.PIXI
  const live2d = pixi && pixi.live2d
  if (!live2d || !live2d.Live2DModel || !canvas || !host) return null
  try {
    const width = host.clientWidth || 142
    const height = host.clientHeight || 266
    const app = new pixi.Application({
      view: canvas,
      width,
      height,
      backgroundAlpha: 0,
      antialias: true,
      autoDensity: true,
      resolution: window.devicePixelRatio || 1,
    })
    const model = await live2d.Live2DModel.from(MODEL_URL, { autoInteract: false })
    app.stage.addChild(model)

    const scale = Math.min(app.screen.width / model.width, app.screen.height / model.height)
    model.scale.set(scale)
    model.anchor.set(0.5, 1)
    model.x = app.screen.width / 2
    model.y = app.screen.height

    return {
      setState(state) {
        const expression = EXPRESSIONS[state]
        if (expression) model.expression(expression)
        const motion = MOTIONS[state]
        if (motion) model.motion(motion)
      },
      destroy() {
        app.destroy(true)
      },
    }
  } catch (error) {
    console.warn('Live2D 加载失败，继续使用 emoji 兜底', error)
    return null
  }
}
