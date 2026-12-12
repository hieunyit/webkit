import './index.css';
import { createApp } from '@hieunyit/webkit-app';
import inventory from './modules/inventory';

createApp({
  modules: [inventory],
  brand: {
    name: 'FCI Inventory',
    primaryColor: '#1d4ed8',
    primaryForegroundColor: '#ffffff',
  },
}).mount('#root');
