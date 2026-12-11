<template>
  <div class="xc-splash" aria-hidden="true">
    <svg class="xc-splash-logo" viewBox="0 0 1024 1024">
      <defs>
        <linearGradient id="xcSplashTile" x1="512" y1="100" x2="512" y2="924" gradientUnits="userSpaceOnUse">
          <stop offset="0%" class="xc-splash-tile-from" stop-color="#FFFFFF" />
          <stop offset="100%" class="xc-splash-tile-to" stop-color="#F1F5FB" />
        </linearGradient>
        <linearGradient id="xcSplashArch" x1="256" y1="710" x2="760" y2="300" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#0052FF" />
          <stop offset="50%" stop-color="#1677FF" />
          <stop offset="100%" stop-color="#22D3EE" />
        </linearGradient>
        <linearGradient id="xcSplashXBack" x1="436" y1="720" x2="588" y2="568" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#5B4EFF" />
          <stop offset="52%" stop-color="#9656F5" />
          <stop offset="100%" stop-color="#D666E8" />
        </linearGradient>
        <linearGradient id="xcSplashXFront" x1="436" y1="568" x2="588" y2="720" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#72F2DC" />
          <stop offset="50%" stop-color="#57B8FF" />
          <stop offset="100%" stop-color="#557DFF" />
        </linearGradient>
        <linearGradient id="xcSplashSheen" x1="0" y1="0" x2="1" y2="0">
          <stop offset="0%" stop-color="#57B8FF" stop-opacity="0" />
          <stop offset="28%" class="xc-splash-sheen-tint" stop-color="#57B8FF" />
          <stop offset="50%" stop-color="#FFFFFF" stop-opacity="0.85" />
          <stop offset="72%" class="xc-splash-sheen-tint" stop-color="#57B8FF" />
          <stop offset="100%" stop-color="#57B8FF" stop-opacity="0" />
        </linearGradient>
        <clipPath id="xcSplashTileClip">
          <path d="M 300 100 H 724 C 852 100 924 172 924 300 V 724 C 924 852 852 924 724 924 H 300 C 172 924 100 852 100 724 V 300 C 100 172 172 100 300 100 Z" />
        </clipPath>
      </defs>
      <g class="xc-splash-tile">
        <path d="M 300 100 H 724 C 852 100 924 172 924 300 V 724 C 924 852 852 924 724 924 H 300 C 172 924 100 852 100 724 V 300 C 100 172 172 100 300 100 Z" fill="url(#xcSplashTile)" />
        <path class="xc-splash-edge" d="M 300 100 H 724 C 852 100 924 172 924 300 V 724 C 924 852 852 924 724 924 H 300 C 172 924 100 852 100 724 V 300 C 100 172 172 100 300 100 Z" fill="none" stroke-width="10" />
      </g>
      <path
        class="xc-splash-arch"
        d="M 272 698 L 466 346 C 488 306 536 306 558 346 L 752 698"
        fill="none"
        stroke="url(#xcSplashArch)"
        stroke-width="106"
        stroke-linecap="round"
        stroke-linejoin="round"
        pathLength="1"
      />
      <line class="xc-splash-x1" x1="440" y1="718" x2="584" y2="574" stroke="url(#xcSplashXBack)" stroke-width="56" stroke-linecap="round" pathLength="1" />
      <line class="xc-splash-x2" x1="440" y1="574" x2="584" y2="718" stroke="url(#xcSplashXFront)" stroke-width="56" stroke-linecap="round" pathLength="1" />
      <g clip-path="url(#xcSplashTileClip)">
        <rect class="xc-splash-sheen" x="-130" y="0" width="260" height="1024" fill="url(#xcSplashSheen)" />
      </g>
    </svg>
  </div>
</template>

<style scoped>
.xc-splash {
  width: 72px;
  height: 72px;
  border-radius: 20px;
}
.xc-splash-logo {
  display: block;
  width: 100%;
  height: 100%;
  overflow: visible;
}
.xc-splash-tile {
  transform-origin: 512px 512px;
  animation: xc-splash-pop 0.5s var(--ease) both;
}
.xc-splash-edge {
  stroke: var(--splash-tile-edge);
}
.xc-splash-tile-from {
  stop-color: var(--splash-tile-from);
}
.xc-splash-tile-to {
  stop-color: var(--splash-tile-to);
}
.xc-splash-sheen-tint {
  stop-color: var(--splash-sheen-tint-color);
  stop-opacity: var(--splash-sheen-tint);
}
.xc-splash-arch,
.xc-splash-x1,
.xc-splash-x2 {
  stroke-dasharray: 1;
  stroke-dashoffset: 1;
}
.xc-splash-arch { animation: xc-splash-draw 0.95s var(--ease) 0.3s both; }
.xc-splash-x1 { animation: xc-splash-draw 0.42s var(--ease) 1.05s both; }
.xc-splash-x2 { animation: xc-splash-draw 0.42s var(--ease) 1.2s both; }
.xc-splash-sheen {
  transform: translateX(1300px) skewX(-18deg);
  animation: xc-splash-sheen 4.6s cubic-bezier(0.45, 0, 0.25, 1) 1.9s infinite;
}
@keyframes xc-splash-pop {
  from { opacity: 0; transform: scale(0.84); }
  to { opacity: 1; transform: none; }
}
@keyframes xc-splash-draw {
  from { stroke-dashoffset: 1; opacity: 0; }
  6% { opacity: 1; }
  to { stroke-dashoffset: 0; opacity: 1; }
}
@keyframes xc-splash-sheen {
  0% { transform: translateX(-300px) skewX(-18deg); }
  34% { transform: translateX(1300px) skewX(-18deg); }
  100% { transform: translateX(1300px) skewX(-18deg); }
}
</style>
