<script setup>
import { computed } from 'vue'

const props = defineProps({
  overview: { type: Object, required: true },
})

const stages = computed(() => (Array.isArray(props.overview.stages) ? props.overview.stages : []))
</script>

<template>
  <section class="tab-panel" data-panel="about" role="tabpanel">
    <div class="about">
      <div class="about__hero">
        <div class="about__logo">🐱</div>
        <h3>wordling · 桌宠单词抽查</h3>
      </div>

      <h4>软件说明</h4>
      <p>wordling 是一只住在桌面边缘的单词桌宠：到点抽查到期单词，你输入中文释义，答对会得到夸奖，答错会看到答案。它用间隔重复和主动回忆帮助你长期记住单词。</p>

      <h4>艾宾浩斯遗忘曲线</h4>
      <p>1885 年，德国心理学家赫尔曼·艾宾浩斯（Hermann Ebbinghaus）通过记忆实验发现：遗忘在刚学完后最快，随后逐渐变慢，即“先快后慢”。具体保持率会因材料、理解程度和个体差异而不同。</p>

      <div class="curve-card">
        <svg class="curve" viewBox="0 0 560 220" role="img" aria-label="艾宾浩斯遗忘曲线示意图">
          <line x1="46" y1="176" x2="536" y2="176" stroke="#cfdbe5" stroke-width="1.5" />
          <line x1="46" y1="24" x2="46" y2="176" stroke="#cfdbe5" stroke-width="1.5" />
          <line x1="46" y1="62" x2="536" y2="62" stroke="#eef3f7" stroke-width="1" stroke-dasharray="4 5" />
          <line x1="46" y1="100" x2="536" y2="100" stroke="#eef3f7" stroke-width="1" stroke-dasharray="4 5" />
          <line x1="46" y1="138" x2="536" y2="138" stroke="#eef3f7" stroke-width="1" stroke-dasharray="4 5" />
          <text x="12" y="32" class="curve__label">100%</text>
          <text x="17" y="106" class="curve__label">50%</text>
          <text x="18" y="180" class="curve__label">0%</text>
          <path d="M 50 28 C 66 52, 82 82, 108 96 S 156 112, 196 119 S 304 138, 432 148 S 505 153, 532 155" fill="none" stroke="#5dade2" stroke-width="3.5" stroke-linecap="round" />
          <circle cx="108" cy="96" r="4" fill="#fff" stroke="#5dade2" stroke-width="2.5" />
          <circle cx="196" cy="119" r="4" fill="#fff" stroke="#5dade2" stroke-width="2.5" />
          <circle cx="306" cy="138" r="4" fill="#fff" stroke="#5dade2" stroke-width="2.5" />
          <circle cx="432" cy="148" r="4" fill="#fff" stroke="#5dade2" stroke-width="2.5" />
          <text x="83" y="196" class="curve__label">20分钟</text>
          <text x="171" y="196" class="curve__label">1小时</text>
          <text x="281" y="196" class="curve__label">1天</text>
          <text x="411" y="196" class="curve__label">6天</text>
          <text x="499" y="196" class="curve__label">31天</text>
          <text x="178" y="16" class="curve__caption">记忆保持率（示意）</text>
        </svg>
        <p class="curve-card__caption">示意图：遗忘先快后慢。经典实验中，20 分钟、1 小时、1 天、6 天后的保持率近似为 58%、44%、33%、25%，实际因人因材料而异。</p>
      </div>

      <h4>自动复习阶段</h4>
      <div class="table-wrap stage-table-wrap">
        <table class="data-table stage-table">
          <thead>
            <tr>
              <th>复习阶段</th>
              <th>距上次复习的时间</th>
            </tr>
          </thead>
          <tbody id="stageTableBody">
            <template v-if="!stages.length">
              <tr>
                <td class="table-empty" colspan="2">暂无复习阶段</td>
              </tr>
            </template>
            <template v-else>
              <tr v-for="stage in stages" :key="stage.number">
                <td class="cell-stage">第 {{ stage.number }} 阶段</td>
                <td class="cell-interval">{{ stage.interval }}</td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>

      <h4>设计初衷</h4>
      <p>把复习安排在“快要忘记”的时候，比考前突击更省力。每个单词都有掌握程度，软件会按 20 分钟、1 小时、1 天、2 天、4 天、7 天、15 天、30 天、60 天的艾宾浩斯阶段自动安排下次复习；答对提升掌握程度并进入下一阶段，答错降低掌握程度并回到第一阶段。下次复习时间相近的单词会自动编成一组一起复习。</p>
    </div>
  </section>
</template>
