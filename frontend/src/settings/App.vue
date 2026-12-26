<script setup>
import { computed, onBeforeUnmount, onMounted, provide, reactive, ref } from 'vue'

import { backend, errorText } from '../shared/wails'
import AboutPanel from './components/AboutPanel.vue'
import AppSettingsPanel from './components/AppSettingsPanel.vue'
import PlanPanel from './components/PlanPanel.vue'
import WordsPanel from './components/WordsPanel.vue'

const tabs = [
  { id: 'plan', label: '复习计划' },
  { id: 'words', label: '单词库', badge: true },
  { id: 'app', label: '软件设置' },
  { id: 'about', label: '关于' },
]

const tab = ref('plan')
const body = ref(null)
const overview = reactive({
  stages: [],
  totalWords: 0,
  masteredWords: 0,
  nextReviewAt: 0,
  dueWords: 0,
  petName: 'Haru',
})
const toast = reactive({ visible: false, text: '', kind: 'ok' })
let timer = null

const wordCount = computed(() => Number(overview.totalWords) || 0)

// showToast 显示提示；text 为内容，kind 为 'error' 时使用错误样式。
function showToast(text, kind = 'ok') {
  clearTimeout(timer)
  toast.text = text
  toast.kind = kind
  toast.visible = true
  timer = setTimeout(() => {
    toast.visible = false
  }, 2600)
}

provide('toast', showToast)

// loadPlan 读取复习计划；失败时保留上次数据并提示错误。
async function loadPlan() {
  if (!backend) return
  try {
    const data = await backend.GetReviewOverview()
    overview.stages = Array.isArray(data && data.stages) ? data.stages : []
    overview.totalWords = Number(data && data.totalWords) || 0
    overview.masteredWords = Number(data && data.masteredWords) || 0
    overview.nextReviewAt = Number(data && data.nextReviewAt) || 0
    overview.dueWords = Number(data && data.dueWords) || 0
    overview.petName = (data && data.petName) || 'Haru'
  } catch (error) {
    console.warn('读取复习计划失败', error)
    showToast('读取复习计划失败：' + errorText(error), 'error')
  }
}

// selectTab 切换标签并重置滚动位置；计划页和关于页会刷新计划数据。
function selectTab(name) {
  tab.value = name
  if (body.value) body.value.scrollTop = 0
  if (name === 'plan' || name === 'about') loadPlan()
}

onMounted(loadPlan)

onBeforeUnmount(() => {
  clearTimeout(timer)
})
</script>

<template>
  <div id="settings" class="settings" role="dialog" aria-label="wordling 设置">
    <header class="settings__header">
      <div class="settings__brand">
        <span class="settings__logo">🐱</span>
        <h2>wordling 设置</h2>
      </div>
    </header>

    <nav class="settings__tabs" role="tablist" aria-label="设置分类">
      <button
        v-for="item in tabs"
        :key="item.id"
        class="tab"
        :class="{ 'is-active': tab === item.id }"
        :data-tab="item.id"
        role="tab"
        :aria-selected="tab === item.id"
        @click="selectTab(item.id)"
      >
        {{ item.label }}
        <span v-if="item.badge" id="wordCount" class="tab__badge">{{ wordCount }}</span>
      </button>
    </nav>

    <div id="settingsBody" ref="body" class="settings__body">
      <PlanPanel v-show="tab === 'plan'" :overview="overview" @go-about="selectTab('about')" />
      <WordsPanel v-show="tab === 'words'" :active="tab === 'words'" @changed="loadPlan" />
      <AppSettingsPanel v-show="tab === 'app'" :active="tab === 'app'" />
      <AboutPanel v-show="tab === 'about'" :overview="overview" />
    </div>

    <div
      id="settingsToast"
      class="settings__toast"
      :class="{ hidden: !toast.visible, 'settings__toast--error': toast.kind === 'error' }"
      role="status"
    >{{ toast.text }}</div>
  </div>
</template>
