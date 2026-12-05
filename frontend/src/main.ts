import { createApp } from 'vue'
import TeacherApp from './teacher/TeacherApp.vue'
import StudentApp from './student/StudentApp.vue'
import { isDesktopStudent } from './student/desktop'
import { loadDesktopPractices } from './student/desktopPractice'
import './style.css'

const isStudent = location.pathname.startsWith('/student')
function mount() {
  createApp(isStudent ? StudentApp : TeacherApp).mount('#app')
}

if (isDesktopStudent) void loadDesktopPractices().then(mount)
else mount()
