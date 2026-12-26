<script setup>
import { computed, onBeforeUnmount, onMounted, provide, reactive, ref } from 'vue'

import { backend, errorText } from '../shared/wails'
import AboutPanel from './components/AboutPanel.vue'
import AppSettingsPanel from './components/AppSettingsPanel.vue'
import PlanPanel from './components/PlanPanel.vue'
import WordsPanel from './components/WordsPanel.vue'

const activeTab = ref('plan')
const settingsBody = ref(null)
const overview = reactive({
  stages: [],
  totalWords: 0,
  masteredWords: 0,
  nextReviewAt: 0,
  dueWords: 0,
  petName: 'Haru',
})
const toast = reactive({ visible: false, text: '', kind: 'ok' })
let toastTimer = null

const totalWords = computed(() => Number(overview.totalWords) || 0)

function showToast(text, kind = 'ok') {
  clearTimeout(toastTimer)
  toast.text = text
  toast.kind = kind
  toast.visible = true
  toastTimer = setTimeout(() => {
    toast.visible = false
  }, 2600)
}

provide('toast', showToast)

async function refreshOverview() {
  if (!backend) return
  const data = await backend.GetReviewOverview()
  overview.stages = Array.isArray(data && data.stages) ? data.stages : []
  overview.totalWords = Number(data && data.totalWords) || 0
  overview.masteredWords = Number(data && data.masteredWords) || 0
  overview.nextReviewAt = Number(data && data.nextReviewAt) || 0
  overview.dueWords = Number(data && data.dueWords) || 0
  overview.petName = (data && data.petName) || 'Haru'
}

function refreshOverviewSafely() {
  return refreshOverview().catch((error) => {
    console.warn('读取复习计划失败', error)
    showToast('读取复习计划失败：' + errorText(error), 'error')
  })
}

function selectTab(name) {
  activeTab.value = name
  if (settingsBody.value) settingsBody.value.scrollTop = 0
  if (name === 'plan' || name === 'about') refreshOverviewSafely()
}

function goAbout() {
  activeTab.value = 'about'
  if (settingsBody.value) settingsBody.value.scrollTop = 0
}

function onWordsChanged() {
  refreshOverviewSafely()
}

onMounted(() => {
  refreshOverviewSafely()
})

onBeforeUnmount(() => {
  clearTimeout(toastTimer)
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
        class="tab"
        :class="{ 'is-active': activeTab === 'plan' }"
        data-tab="plan"
        role="tab"
        :aria-selected="activeTab === 'plan'"
        @click="selectTab('plan')"
      >复习计划</button>
      <button
        class="tab"
        :class="{ 'is-active': activeTab === 'words' }"
        data-tab="words"
        role="tab"
        :aria-selected="activeTab === 'words'"
        @click="selectTab('words')"
      >
        单词库 <span id="wordCount" class="tab__badge">{{ totalWords }}</span>
      </button>
      <button
        class="tab"
        :class="{ 'is-active': activeTab === 'app' }"
        data-tab="app"
        role="tab"
        :aria-selected="activeTab === 'app'"
        @click="selectTab('app')"
      >软件设置</button>
      <button
        class="tab"
        :class="{ 'is-active': activeTab === 'about' }"
        data-tab="about"
        role="tab"
        :aria-selected="activeTab === 'about'"
        @click="selectTab('about')"
      >关于</button>
    </nav>

    <div id="settingsBody" ref="settingsBody" class="settings__body">
      <PlanPanel v-show="activeTab === 'plan'" :overview="overview" @go-about="goAbout" />
      <WordsPanel v-show="activeTab === 'words'" :active="activeTab === 'words'" @changed="onWordsChanged" />
      <AppSettingsPanel v-show="activeTab === 'app'" :active="activeTab === 'app'" />
      <AboutPanel v-show="activeTab === 'about'" :overview="overview" />
    </div>

    <div
      id="settingsToast"
      class="settings__toast"
      :class="{ hidden: !toast.visible, 'settings__toast--error': toast.kind === 'error' }"
      role="status"
    >{{ toast.text }}</div>
  </div>
</template>
