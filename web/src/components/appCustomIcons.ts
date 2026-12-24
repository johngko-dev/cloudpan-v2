// 图片类应用的定制矢量图标（128×128 源稿缩放至 24×24 视窗）。
// 渐变/裁剪 id 使用 __G__ / __H__ 占位，由 AppIcon 按组件实例唯一化后注入。
export const CUSTOM_APP_ICONS: Record<string, string> = {
  // 云绘（yunhui）：自研图像编辑插件，蓝青渐变底 + 白色云朵画笔（与插件 icon.svg 同一视觉语言）
  yunhui: `<g transform="scale(0.1875)">
<defs>
<linearGradient id="__G__" x1="16" y1="8" x2="112" y2="120" gradientUnits="userSpaceOnUse"><stop stop-color="#173A7A"/><stop offset=".55" stop-color="#2563D9"/><stop offset="1" stop-color="#16B8A6"/></linearGradient>
<radialGradient id="__G__hl" cx="34" cy="18" r="98" gradientUnits="userSpaceOnUse"><stop stop-color="#fff" stop-opacity=".34"/><stop offset=".55" stop-color="#fff" stop-opacity=".06"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></radialGradient>
<linearGradient id="__H__" x1="64" y1="5" x2="64" y2="123" gradientUnits="userSpaceOnUse"><stop stop-color="#fff" stop-opacity=".2"/><stop offset=".45" stop-color="#fff" stop-opacity="0"/><stop offset="1" stop-color="#000" stop-opacity=".22"/></linearGradient>
<linearGradient id="__G__b" x1="46" y1="78" x2="102" y2="104" gradientUnits="userSpaceOnUse"><stop stop-color="#FFE08A"/><stop offset="1" stop-color="#FFB31F"/></linearGradient>
</defs>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__G__)"/>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__G__hl)"/>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__H__)"/>
<rect x="5.75" y="5.75" width="116.5" height="116.5" rx="26.25" fill="none" stroke="#fff" stroke-opacity=".26" stroke-width="1.5"/>
<path d="M30 79c0-13 11-22 24-22 4-11 15-19 28-17 15 2 24 13 24 28 8 2 13 9 13 17 0 11-9 20-22 20H38c-13 0-22-9-22-20 0-9 7-16 14-18Z" fill="#FFFFFF" fill-opacity=".93"/>
<path d="M44 94c13-19 32-28 56-30-9 17-22 32-43 41l-13-11Z" fill="url(#__G__b)"/>
<path d="M44 94l-9 17 22-6" fill="#173A7A" opacity=".66"/>
<circle cx="88" cy="40" r="7.5" fill="#fff" opacity=".5"/>
</g>`,
  image: `<g transform="scale(0.1875)">
<defs>
<linearGradient id="__G__" x1="22" y1="10" x2="106" y2="120" gradientUnits="userSpaceOnUse"><stop stop-color="#8B5CF6"/><stop offset=".5" stop-color="#C026D3"/><stop offset="1" stop-color="#BE185D"/></linearGradient>
<radialGradient id="__G__hl" cx="32" cy="18" r="96" gradientUnits="userSpaceOnUse"><stop stop-color="#fff" stop-opacity=".36"/><stop offset=".55" stop-color="#fff" stop-opacity=".07"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></radialGradient>
<linearGradient id="__H__" x1="64" y1="5" x2="64" y2="123" gradientUnits="userSpaceOnUse"><stop stop-color="#fff" stop-opacity=".22"/><stop offset=".45" stop-color="#fff" stop-opacity="0"/><stop offset="1" stop-color="#000" stop-opacity=".2"/></linearGradient>
<linearGradient id="__G__sky" x1="22" y1="24" x2="90" y2="74" gradientUnits="userSpaceOnUse"><stop stop-color="#FDE68A"/><stop offset=".55" stop-color="#FDA4AF"/><stop offset="1" stop-color="#C084FC"/></linearGradient>
<linearGradient id="__G__lensbg" x1="74" y1="69" x2="108" y2="103" gradientUnits="userSpaceOnUse"><stop stop-color="#FDE68A"/><stop offset=".5" stop-color="#FDBA74"/><stop offset="1" stop-color="#C084FC"/></linearGradient>
<clipPath id="__G__clip"><rect x="22" y="24" width="68" height="50" rx="6"/></clipPath>
<clipPath id="__G__lensClip"><circle cx="92" cy="87" r="16.5"/></clipPath>
</defs>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__G__)"/>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__G__hl)"/>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__H__)"/>
<rect x="5.75" y="5.75" width="116.5" height="116.5" rx="26.25" fill="none" stroke="#fff" stroke-opacity=".26" stroke-width="1.5"/>
<g transform="rotate(5 58 56)">
<rect x="20" y="23" width="80" height="68" rx="11" fill="#4C1D95" opacity=".32"/>
<rect x="16" y="18" width="80" height="68" rx="11" fill="#FFFDF8"/>
<g clip-path="url(#__G__clip)">
<rect x="22" y="24" width="68" height="50" fill="url(#__G__sky)"/>
<circle cx="40" cy="39" r="7" fill="#FFF7ED"/>
<path d="M40 58c6-4 11 2 17-2s12 2 22-2 12 2 17-1" stroke="#fff" stroke-opacity=".38" stroke-width="4" stroke-linecap="round" fill="none"/>
<path d="M22 74 L41 50 L55 64 L66 54 L90 74 Z" fill="#8B5CF6" opacity=".66"/>
<path d="M22 74 L36 60 L49 68 L63 57 L90 74 Z" fill="#4C1D95"/>
</g>
<rect x="16" y="18" width="80" height="68" rx="11" fill="none" stroke="#fff" stroke-opacity=".55" stroke-width="1"/>
</g>
<path d="M105 101l11 11" stroke="#4C1D95" stroke-width="10" stroke-linecap="round" opacity=".26"/>
<path d="M104 100l11 11" stroke="#FFFFFF" stroke-width="9" stroke-linecap="round"/>
<path d="M104 100l11 11" stroke="#FBCFE8" stroke-width="3" stroke-linecap="round" opacity=".55"/>
<circle cx="93" cy="88" r="19.5" fill="#4C1D95" opacity=".28"/>
<circle cx="92" cy="87" r="19" fill="#FFFFFF"/>
<g clip-path="url(#__G__lensClip)">
<rect x="75" y="70" width="34" height="34" fill="url(#__G__lensbg)"/>
<circle cx="95" cy="82" r="5.5" fill="#FFF7ED"/>
<path d="M75 104 L88 87 L96 94 L102 86 L110 96 V104 Z" fill="#BE185D" opacity=".62"/>
<circle cx="92" cy="87" r="16.5" fill="#fff" fill-opacity=".12"/>
</g>
<circle cx="92" cy="87" r="18.5" fill="none" stroke="#FFFFFF" stroke-width="4.5"/>
<path d="M82 80a13 13 0 0 1 7.5-6" fill="none" stroke="#FFFFFF" stroke-width="3.2" stroke-linecap="round" opacity=".9"/>

</g>`,
  gallery: `<g transform="scale(0.1875)">
<defs>
<linearGradient id="__G__" x1="22" y1="10" x2="106" y2="120" gradientUnits="userSpaceOnUse"><stop stop-color="#4F8DFF"/><stop offset=".48" stop-color="#5B5BF7"/><stop offset="1" stop-color="#7C3AED"/></linearGradient>
<radialGradient id="__G__hl" cx="32" cy="18" r="96" gradientUnits="userSpaceOnUse"><stop stop-color="#fff" stop-opacity=".36"/><stop offset=".55" stop-color="#fff" stop-opacity=".07"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></radialGradient>
<linearGradient id="__H__" x1="64" y1="5" x2="64" y2="123" gradientUnits="userSpaceOnUse"><stop stop-color="#fff" stop-opacity=".22"/><stop offset=".45" stop-color="#fff" stop-opacity="0"/><stop offset="1" stop-color="#000" stop-opacity=".2"/></linearGradient>
<linearGradient id="__G__t1bg" x1="20" y1="19" x2="60" y2="58" gradientUnits="userSpaceOnUse"><stop stop-color="#FDBA74"/><stop offset="1" stop-color="#FB7185"/></linearGradient>
<linearGradient id="__G__t2bg" x1="64" y1="19" x2="104" y2="58" gradientUnits="userSpaceOnUse"><stop stop-color="#4338CA"/><stop offset="1" stop-color="#8B5CF6"/></linearGradient>
<linearGradient id="__G__t3bg" x1="20" y1="63" x2="60" y2="102" gradientUnits="userSpaceOnUse"><stop stop-color="#67E8F9"/><stop offset="1" stop-color="#0284C7"/></linearGradient>
<linearGradient id="__G__t4bg" x1="64" y1="63" x2="104" y2="102" gradientUnits="userSpaceOnUse"><stop stop-color="#A3E635"/><stop offset="1" stop-color="#15803D"/></linearGradient>
<clipPath id="__G__t1"><rect x="20" y="19" width="40" height="39" rx="7"/></clipPath>
<clipPath id="__G__t2"><rect x="64" y="19" width="40" height="39" rx="7"/></clipPath>
<clipPath id="__G__t3"><rect x="20" y="63" width="40" height="39" rx="7"/></clipPath>
<clipPath id="__G__t4"><rect x="64" y="63" width="40" height="39" rx="7"/></clipPath>
</defs>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__G__)"/>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__G__hl)"/>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__H__)"/>
<rect x="5.75" y="5.75" width="116.5" height="116.5" rx="26.25" fill="none" stroke="#fff" stroke-opacity=".26" stroke-width="1.5"/>
<rect x="17" y="17" width="96" height="94" rx="17" fill="#1E1B4B" opacity=".28"/>
<rect x="14" y="13" width="96" height="94" rx="17" fill="#FFFFFF"/>
<rect x="14" y="13" width="96" height="94" rx="17" fill="none" stroke="#fff" stroke-width="1"/>
<g clip-path="url(#__G__t1)">
<rect x="20" y="19" width="40" height="39" fill="url(#__G__t1bg)"/>
<circle cx="38" cy="31" r="5.5" fill="#FFF2B2"/>
<path d="M20 58 L33 39 L42 49 L49 41 L60 56 V58 Z" fill="#7C2D12" opacity=".55"/>
<path d="M20 58 L30 47 L39 53 L48 46 L60 58 Z" fill="#431407"/>
</g>
<g clip-path="url(#__G__t2)">
<rect x="64" y="19" width="40" height="39" fill="url(#__G__t2bg)"/>
<path d="M92 25.5a6.2 6.2 0 1 0 4.8 10.3 5.2 5.2 0 1 1-4.8-10.3z" fill="#FDE68A"/>
<circle cx="73" cy="29" r="1.4" fill="#fff" opacity=".95"/>
<circle cx="97" cy="43" r="1" fill="#fff" opacity=".9"/>
<circle cx="75" cy="46" r=".9" fill="#fff" opacity=".75"/>
</g>
<g clip-path="url(#__G__t3)">
<rect x="20" y="63" width="40" height="39" fill="url(#__G__t3bg)"/>
<circle cx="43" cy="77" r="5.5" fill="#FFF7D6"/>
<path d="M20 87c6-3.5 11 2.5 18-1s12 2.5 22-1v19H20z" fill="#0369A1" opacity=".62"/>
<path d="M20 94c7-3 12 2 19-1s13 2.5 21-1v11H20z" fill="#075985" opacity=".65"/>
<path d="M27 91c5-2 8 1 13-1M56 89c4-1.5 8 1 12-1" stroke="#E0F2FE" stroke-width="1.8" stroke-linecap="round" opacity=".8" fill="none"/>
</g>
<g clip-path="url(#__G__t4)">
<rect x="64" y="63" width="40" height="39" fill="url(#__G__t4bg)"/>
<path d="M73 100 L80 75 L87 100 Z" fill="#166534"/>
<path d="M84 100 L91 70 L98 100 Z" fill="#14532D"/>
<path d="M95 100 L101 81 L107 100 Z" fill="#166534"/>
<circle cx="75" cy="73" r="4.5" fill="#FEF08A" opacity=".9"/>
</g>
<rect x="14" y="13" width="96" height="94" rx="17" fill="none" stroke="#fff" stroke-opacity=".55" stroke-width="1.2"/>

</g>`,
  imageedit: `<g transform="scale(0.1875)">
<defs>
<linearGradient id="__G__" x1="22" y1="10" x2="106" y2="120" gradientUnits="userSpaceOnUse"><stop stop-color="#FF9F5A"/><stop offset=".5" stop-color="#FF5A5F"/><stop offset="1" stop-color="#BE123C"/></linearGradient>
<radialGradient id="__G__hl" cx="32" cy="18" r="96" gradientUnits="userSpaceOnUse"><stop stop-color="#fff" stop-opacity=".36"/><stop offset=".55" stop-color="#fff" stop-opacity=".07"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></radialGradient>
<linearGradient id="__H__" x1="64" y1="5" x2="64" y2="123" gradientUnits="userSpaceOnUse"><stop stop-color="#fff" stop-opacity=".22"/><stop offset=".45" stop-color="#fff" stop-opacity="0"/><stop offset="1" stop-color="#000" stop-opacity=".2"/></linearGradient>
<linearGradient id="__G__sky" x1="23" y1="25" x2="90" y2="73" gradientUnits="userSpaceOnUse"><stop stop-color="#8BE9FF"/><stop offset=".55" stop-color="#C9F3FF"/><stop offset="1" stop-color="#FFE7A8"/></linearGradient>
<linearGradient id="__G__star" x1="78" y1="64" x2="99" y2="100" gradientUnits="userSpaceOnUse"><stop stop-color="#FFF8C9"/><stop offset=".5" stop-color="#FFE066"/><stop offset="1" stop-color="#FFB020"/></linearGradient>
<clipPath id="__G__clip"><rect x="23" y="25" width="67" height="48" rx="6"/></clipPath>
</defs>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__G__)"/>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__G__hl)"/>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__H__)"/>
<rect x="5.75" y="5.75" width="116.5" height="116.5" rx="26.25" fill="none" stroke="#fff" stroke-opacity=".26" stroke-width="1.5"/>
<g transform="rotate(-7 57 56)">
<rect x="20" y="24" width="79" height="70" rx="11" fill="#4A0725" opacity=".30"/>
<rect x="17" y="19" width="79" height="70" rx="11" fill="#FFFDF8"/>
<g clip-path="url(#__G__clip)">
<rect x="23" y="25" width="67" height="48" fill="url(#__G__sky)"/>
<circle cx="74" cy="38" r="7" fill="#FFD166"/>
<path d="M23 73 L42 47 L55 62 L65 52 L90 73 Z" fill="#22A7B8" opacity=".72"/>
<path d="M23 73 L37 58 L49 66 L63 55 L90 73 Z" fill="#0E7490"/>
</g>
<rect x="17" y="19" width="79" height="70" rx="11" fill="none" stroke="#fff" stroke-opacity=".55" stroke-width="1"/>
</g>
<g transform="translate(88 83)">
<path d="M0 -22 L5.8 -5.8 L22 0 L5.8 5.8 L0 22 L-5.8 5.8 L-22 0 L-5.8 -5.8 Z" fill="#7F1D1D" opacity=".25" transform="translate(2.5 3.5)"/>
<path d="M0 -22 L5.8 -5.8 L22 0 L5.8 5.8 L0 22 L-5.8 5.8 L-22 0 L-5.8 -5.8 Z" fill="url(#__G__star)"/>
<circle r="5" fill="#FFFBD6"/>
</g>
<g transform="translate(107 54) scale(.42)">
<path d="M0 -22 L5.8 -5.8 L22 0 L5.8 5.8 L0 22 L-5.8 5.8 L-22 0 L-5.8 -5.8 Z" fill="#FFF1A8"/>
</g>
<circle cx="103" cy="104" r="3.2" fill="#FFE8A3" opacity=".95"/>

</g>`,
  wallpapers: `<g transform="scale(0.1875)">
<defs>
<linearGradient id="__G__" x1="22" y1="10" x2="106" y2="120" gradientUnits="userSpaceOnUse"><stop stop-color="#2DD4BF"/><stop offset=".46" stop-color="#06B6D4"/><stop offset="1" stop-color="#0E7490"/></linearGradient>
<radialGradient id="__G__hl" cx="32" cy="18" r="96" gradientUnits="userSpaceOnUse"><stop stop-color="#fff" stop-opacity=".36"/><stop offset=".55" stop-color="#fff" stop-opacity=".07"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></radialGradient>
<linearGradient id="__H__" x1="64" y1="5" x2="64" y2="123" gradientUnits="userSpaceOnUse"><stop stop-color="#fff" stop-opacity=".22"/><stop offset=".45" stop-color="#fff" stop-opacity="0"/><stop offset="1" stop-color="#000" stop-opacity=".2"/></linearGradient>
<linearGradient id="__G__sky" x1="20" y1="22" x2="106" y2="78" gradientUnits="userSpaceOnUse"><stop stop-color="#38BDF8"/><stop offset=".52" stop-color="#A78BFA"/><stop offset="1" stop-color="#FBCFE8"/></linearGradient>
<linearGradient id="__G__badge" x1="86" y1="82" x2="116" y2="118" gradientUnits="userSpaceOnUse"><stop stop-color="#FFE66D"/><stop offset="1" stop-color="#F59E0B"/></linearGradient>
<clipPath id="__G__scr"><rect x="20" y="22" width="86" height="56" rx="6"/></clipPath>
</defs>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__G__)"/>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__G__hl)"/>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__H__)"/>
<rect x="5.75" y="5.75" width="116.5" height="116.5" rx="26.25" fill="none" stroke="#fff" stroke-opacity=".26" stroke-width="1.5"/>
<rect x="19" y="23" width="96" height="73" rx="13" fill="#052E36" opacity=".26"/>
<rect x="14" y="16" width="98" height="74" rx="12" fill="#F8FAFC"/>
<g clip-path="url(#__G__scr)">
<rect x="20" y="22" width="86" height="56" fill="url(#__G__sky)"/>
<circle cx="84" cy="36" r="8" fill="#FFF7D6"/>
<path d="M20 78 L46 45 L64 65 L77 52 L107 78 Z" fill="#6366F1" opacity=".58"/>
<path d="M20 78 L37 58 L52 71 L68 56 L107 78 Z" fill="#0F766E"/>
<path d="M20 78 L34 67 L45 74 L58 63 L76 78 Z" fill="#115E59" opacity=".7"/>
</g>
<rect x="20" y="22" width="86" height="56" rx="6" fill="none" stroke="#fff" stroke-opacity=".5" stroke-width="1"/>
<rect x="55" y="90" width="16" height="8" fill="#F8FAFC"/>
<rect x="40" y="96" width="46" height="7" rx="3.5" fill="#F8FAFC"/>
<circle cx="101" cy="100" r="18" fill="#0F172A" opacity=".22"/>
<circle cx="101" cy="99" r="17" fill="url(#__G__badge)"/>
<circle cx="101" cy="99" r="17" fill="none" stroke="#fff" stroke-width="2.2" stroke-opacity=".9"/>
<g transform="translate(92 90) scale(.78)" fill="none" stroke="#fff" stroke-width="3.3" stroke-linecap="round" stroke-linejoin="round">
<path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"/>
<path d="M21 3v5h-5"/>
<path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"/>
<path d="M8 16H3v5"/>
</g>

</g>`,
  weather: `<g transform="scale(0.1875)">
<defs>
<linearGradient id="__G__" x1="16" y1="8" x2="112" y2="122" gradientUnits="userSpaceOnUse"><stop stop-color="#38BDF8"/><stop offset=".55" stop-color="#3B82F6"/><stop offset="1" stop-color="#1D4ED8"/></linearGradient>
<radialGradient id="__G__hl" cx="34" cy="20" r="96" gradientUnits="userSpaceOnUse"><stop stop-color="#fff" stop-opacity=".36"/><stop offset=".55" stop-color="#fff" stop-opacity=".07"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></radialGradient>
<linearGradient id="__H__" x1="64" y1="5" x2="64" y2="123" gradientUnits="userSpaceOnUse"><stop stop-color="#fff" stop-opacity=".18"/><stop offset=".45" stop-color="#fff" stop-opacity="0"/><stop offset="1" stop-color="#000" stop-opacity=".22"/></linearGradient>
<radialGradient id="__G__sun" cx="46" cy="38" r="34" gradientUnits="userSpaceOnUse"><stop stop-color="#FFF4B8"/><stop offset=".55" stop-color="#FDE047"/><stop offset="1" stop-color="#F59E0B"/></radialGradient>
<linearGradient id="__G__cloud" x1="46" y1="50" x2="90" y2="98" gradientUnits="userSpaceOnUse"><stop stop-color="#FFFFFF"/><stop offset="1" stop-color="#DBEAFE"/></linearGradient>
<linearGradient id="__G__rain" x1="0" y1="0" x2="1" y2="1"><stop stop-color="#BAE6FD"/><stop offset="1" stop-color="#38BDF8"/></linearGradient>
</defs>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__G__)"/>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__G__hl)"/>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__H__)"/>
<rect x="5.75" y="5.75" width="116.5" height="116.5" rx="26.25" fill="none" stroke="#fff" stroke-opacity=".26" stroke-width="1.5"/>
<g stroke="#FDE68A" stroke-width="5.5" stroke-linecap="round"><path d="M39 14v9M39 53v9M18 38h9M51 38h9M24.1 23.1l6.4 6.4M47.5 46.5l6.4 6.4M53.9 23.1l-6.4 6.4M30.5 46.5l-6.4 6.4"/></g>
<circle cx="39" cy="38" r="17" fill="url(#__G__sun)"/>
<circle cx="33.5" cy="32" r="6" fill="#fff" opacity=".28"/>
<path d="M42 95h40.5c11.9 0 20.5-7.8 20.5-18.4 0-9.8-7.6-17.2-17.8-18.1-3.5-10.3-12.6-17.5-23.8-17.5-12.2 0-22.2 8.3-24.8 19.7C26.7 62.1 20 69.1 20 78.1 20 87.9 29.1 95 42 95Z" fill="#1D4ED8" opacity=".22"/>
<path d="M42 92h40.5c11.9 0 20.5-7.8 20.5-18.4 0-9.8-7.6-17.2-17.8-18.1-3.5-10.3-12.6-17.5-23.8-17.5-12.2 0-22.2 8.3-24.8 19.7C26.7 59.1 20 66.1 20 75.1 20 84.9 29.1 92 42 92Z" fill="url(#__G__cloud)"/>
<path d="M42 88h38c8 0 14.5-4.5 16.5-11.5" fill="none" stroke="#fff" stroke-opacity=".65" stroke-width="2.2" stroke-linecap="round"/>
<g stroke="url(#__G__rain)" stroke-width="5" stroke-linecap="round"><path d="M42 102l-3 9M57 102l-3 9M72 102l-3 9"/></g>
</g>`,
  yunmu: `<g transform="scale(0.1875)">
<defs>
<linearGradient id="__G__bg" x1="6" y1="6" x2="122" y2="122" gradientUnits="userSpaceOnUse"><stop stop-color="#173A7A"/><stop offset=".55" stop-color="#2563D9"/><stop offset="1" stop-color="#16B8A6"/></linearGradient>
<linearGradient id="__G__play" x1="52" y1="40" x2="92" y2="88" gradientUnits="userSpaceOnUse"><stop stop-color="#FFE08A"/><stop offset="1" stop-color="#FFB31F"/></linearGradient>
<linearGradient id="__G__hl" x1="18" y1="8" x2="110" y2="124" gradientUnits="userSpaceOnUse"><stop stop-color="#fff" stop-opacity=".34"/><stop offset=".55" stop-color="#fff" stop-opacity=".05"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></linearGradient>
</defs>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__G__bg)"/>
<rect x="5" y="5" width="118" height="118" rx="27" fill="url(#__G__hl)"/>
<rect x="5.75" y="5.75" width="116.5" height="116.5" rx="26.25" fill="none" stroke="#fff" stroke-opacity=".28" stroke-width="1.5"/>
<rect x="20" y="36" width="88" height="60" rx="12" fill="none" stroke="#fff" stroke-opacity=".86" stroke-width="4.6"/>
<g stroke="#fff" stroke-opacity=".7" stroke-width="4.2" stroke-linecap="round"><path d="M30 36v60M98 36v60M20 52h10M20 80h10M98 52h10M98 80h10"/></g>
<path d="M54 50.5c0-2.4 2.6-3.8 4.6-2.6l24.4 14.9c2 1.2 2 4 0 5.2L58.6 83c-2 1.2-4.6-.2-4.6-2.6V50.5Z" fill="url(#__G__play)"/>
<g stroke="#7EF0D8" stroke-width="3.6" stroke-linecap="round" fill="none" opacity=".86"><path d="M34 89c6 7 13 11 20 12M34 76c10 5 16 7 24 8"/></g>
</g>`,
}
