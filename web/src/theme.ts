import type { ThemeConfig } from 'antd'

export const brand = {
  primary: '#1E40AF',
  primaryHover: '#1D4ED8',
  secondary: '#2563EB',
  accent: '#F59E0B',
  bg: '#F8FAFC',
  sider: '#0F172A',
  border: '#E2E8F0',
  text: '#0F172A',
  textMuted: '#475569',
  success: '#15803D',
  warning: '#B45309',
  danger: '#B91C1C',
  info: '#2563EB',
}

export const antdTheme: ThemeConfig = {
  token: {
    colorPrimary: brand.primary,
    colorInfo: brand.info,
    colorSuccess: brand.success,
    colorWarning: brand.warning,
    colorError: brand.danger,
    colorBgLayout: brand.bg,
    colorBorderSecondary: brand.border,
    colorText: brand.text,
    colorTextSecondary: brand.textMuted,
    colorTextTertiary: '#64748B',
    borderRadius: 6,
    controlHeight: 32,
    fontSize: 13,
    fontFamily:
      '"Fira Sans", -apple-system, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif',
    fontFamilyCode: '"Fira Code", ui-monospace, monospace',
  },
  components: {
    Layout: {
      siderBg: brand.sider,
      bodyBg: brand.bg,
      headerBg: '#FFFFFF',
      headerHeight: 56,
      headerPadding: '0 20px',
    },
    Menu: {
      darkItemBg: brand.sider,
      darkSubMenuItemBg: brand.sider,
      darkItemSelectedBg: brand.primary,
      darkItemHoverBg: '#1E293B',
      itemMarginInline: 8,
      itemHeight: 38,
    },
    Table: {
      headerBg: '#F1F5F9',
      headerColor: '#334155',
      rowHoverBg: '#EFF6FF',
      cellPaddingBlockSM: 8,
      cellPaddingInlineSM: 12,
      borderColor: brand.border,
    },
    Card: {
      headerBg: 'transparent',
      paddingLG: 18,
    },
    Steps: {
      colorPrimary: brand.primary,
    },
  },
}
