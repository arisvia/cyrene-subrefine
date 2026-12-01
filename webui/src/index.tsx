import './lib/migrate-legacy-storage'
import { render } from 'solid-js/web'
import App from './App'
import './styles/app.css'

const root = document.getElementById('root')

render(() => <App />, root!)
