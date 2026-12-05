import { createApp } from 'vue'
import App from './App.vue'
import router from './router'
import './style.css'

const app = createApp(App)
app.use(router)
// Mount app shell immediately so dark layout/sidebar paints before lazy route chunks finish loading
app.mount('#app')
