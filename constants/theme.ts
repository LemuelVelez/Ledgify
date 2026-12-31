import { useColorScheme } from "react-native";
export const colors = {
  background: "#F6F7FB", card: "#FFFFFF", text: "#172033", muted: "#505C70", border: "#D8DDE7",
  primary: "#1C236B", primarySoft: "#E8EAFB", onPrimary: "#FFFFFF", accent: "#FE3B27", highlight: "#FAF368",
  danger: "#B42318", dangerSurface: "#B42318", success: "#027200", warning: "#895000", white: "#FFFFFF", shadow: "#0F172A", overlay: "#00000088",
};
export type Palette = typeof colors;
export const darkColors: Palette = { ...colors, background: "#111522", card: "#1D2333", text: "#F1F3FA", muted: "#B9C3D6", border: "#47516A", primary: "#B8BFFF", primarySoft: "#30375E", onPrimary: "#171D55", danger: "#FFB4A9", success: "#82DA83", warning: "#FFD18A", shadow: "#000000" };
export function usePalette(): Palette { return useColorScheme() === "dark" ? darkColors : colors; }
export const spacing = { xs: 6, sm: 10, md: 16, lg: 20, xl: 28 };
export const radius = { md: 12, lg: 16, xl: 22 };
export const typeScale = { caption: 12, body: 15, heading: 20, title: 28, amount: 36 };
export const tabSpacing = { height: 60, icon: 23, label: 11 };
