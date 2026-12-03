import {defineConfig} from '@playwright/test'

export default defineConfig({
  testDir:'./tests',
  testMatch:'**/*.spec.ts',
  workers:1,
  use:{
    baseURL:process.env.FLOWLAB_TEST_URL??'http://127.0.0.1:18077',
    launchOptions:process.env.CHROMIUM?{executablePath:process.env.CHROMIUM}:undefined,
  },
})
