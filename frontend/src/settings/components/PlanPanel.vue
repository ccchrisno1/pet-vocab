<script setup>
import { computed, onBeforeUnmount, ref } from 'vue'

import { formatDue } from '../../shared/utils'

const props = defineProps({
  overview: { type: Object, required: true },
})
const emit = defineEmits(['go-about'])

const tipVisible = ref(false)
let tipTimer = null

// showTip 显示复习安排说明。
function showTip() {
  clearTimeout(tipTimer)
  tipVisible.value = true
}

// hideTipSoon 稍后隐藏说明，便于鼠标从问号移到提示框。
function hideTipSoon() {
  clearTimeout(tipTimer)
  tipTimer = setTimeout(() => {
    tipVisible.value = false
  }, 160)
}

// onHelpKeydown 允许用键盘打开说明。
function onHelpKeydown(event) {
  if (event.key === 'Enter' || event.key === ' ') {
    event.preventDefault()
    showTip()
  }
}

// goAbout 关闭说明并通知父组件切换到关于页。
function goAbout() {
  tipVisible.value = false
  emit('go-about')
}

const nextReviewText = computed(() => formatDue(props.overview.nextReviewAt))

onBeforeUnmount(() => clearTimeout(tipTimer))
</script>

<template>
  <section class="tab-panel" data-panel="plan" role="tabpanel">
    <div class="plan-overview">
      <div class="overview-summary">
        <div class="overview-stat overview-stat--primary">
          <span>单词总数</span>
          <b id="overviewTotal">{{ overview.totalWords || 0 }}</b>
        </div>
        <div class="overview-stat overview-stat--mastered">
          <span>已掌握单词数</span>
          <b id="overviewMastered">{{ overview.masteredWords || 0 }}</b>
        </div>
      </div>

      <div class="overview-details">
        <div class="overview-detail overview-detail--next">
          <span class="overview-detail__label">
            下次复习时间
            <span
              id="reviewTimeHelp"
              class="plan-help"
              tabindex="0"
              role="button"
              aria-label="查看复习安排说明"
              aria-describedby="reviewTimeTip"
              :aria-expanded="tipVisible"
              @mouseenter="showTip"
              @mouseleave="hideTipSoon"
              @focus="showTip"
              @blur="hideTipSoon"
              @click.prevent="showTip"
              @keydown="onHelpKeydown"
            >?</span>
          </span>
          <b id="nextReviewAt">{{ nextReviewText }}</b>
          <div
            id="reviewTimeTip"
            class="plan-help__tip"
            :class="{ 'is-visible': tipVisible }"
            role="tooltip"
            @mouseenter="showTip"
            @mouseleave="hideTipSoon"
          >
            <p>每个单词会按艾宾浩斯遗忘曲线自动安排复习：20 分钟、1 小时、1 天……具体阶段和间隔可以在“关于”页查看。</p>
            <button id="btnGoAbout" type="button" class="plan-help__link" @click="goAbout">查看自动复习阶段 →</button>
          </div>
        </div>
        <div class="overview-detail">
          <span class="overview-detail__label">待复习单词数</span>
          <b id="overviewDue">{{ overview.dueWords || 0 }}</b>
        </div>
        <div class="overview-detail overview-detail--pet">
          <span class="overview-detail__label">带你复习的桌宠</span>
          <div class="overview-pet">
            <span class="overview-pet__avatar">🐱</span>
            <b id="reviewPetName">{{ overview.petName || 'Haru' }}</b>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
