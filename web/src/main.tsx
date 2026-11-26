import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { createRoot } from 'react-dom/client';
import { BrowserRouter } from 'react-router-dom';
import { AppRoutes } from '@/App';
import { AuthProvider } from '@/context/AuthContext';
import '@/styles.css';

const theme = {
  token: {
    colorPrimary: '#2f7782',
    colorInfo: '#2f7782',
    colorSuccess: '#3b8b73',
    colorWarning: '#b7822d',
    colorError: '#bd514b',
    colorText: '#243743',
    colorTextSecondary: '#687b86',
    colorBorder: '#dbe5e8',
    colorBgLayout: '#f3f6f7',
    borderRadius: 6,
    fontFamily: '"Avenir Next", "PingFang SC", "Microsoft YaHei", system-ui, sans-serif',
    controlHeight: 36,
  },
  components: {
    Layout: {
      siderBg: '#172f3f',
      headerBg: '#ffffff',
      bodyBg: '#f3f6f7',
    },
    Menu: {
      darkItemBg: '#172f3f',
      darkSubMenuItemBg: '#172f3f',
      darkItemSelectedBg: '#285262',
      darkItemHoverBg: '#203d4d',
      darkItemColor: '#aebfc7',
    },
    Card: {
      borderRadiusLG: 8,
    },
    Table: {
      headerBg: '#f5f8f9',
      headerColor: '#526773',
      rowHoverBg: '#f5f9fa',
    },
  },
};

createRoot(document.getElementById('root')!).render(
  <ConfigProvider locale={zhCN} theme={theme} button={{ autoInsertSpace: false }}>
    <AntdApp>
      <BrowserRouter>
        <AuthProvider>
          <AppRoutes />
        </AuthProvider>
      </BrowserRouter>
    </AntdApp>
  </ConfigProvider>,
);
