export function Device({ active }: { active: boolean }) {
  return (
    <svg className="device" viewBox="0 0 320 200" aria-hidden="true">
      <defs>
        <linearGradient id="edge">
          <stop stopColor="#6585ee" />
          <stop offset=".5" stopColor="#bbcdff" />
          <stop offset=".51" stopColor="#4667db" />
          <stop offset="1" stopColor="#2144bc" />
        </linearGradient>
        <linearGradient id="top" x2="1" y2="1">
          <stop stopColor="white" />
          <stop offset="1" stopColor="#d5e1ff" />
        </linearGradient>
        <linearGradient id="core" x2=".3" y2="1">
          <stop stopColor="#718fff" />
          <stop offset="1" stopColor="#2749d4" />
        </linearGradient>
        <pattern id="dots" width="18" height="10" patternUnits="userSpaceOnUse">
          <circle cx="2" cy="2" r="1" fill="#9eb5ee" />
          <circle cx="11" cy="7" r="1" fill="#9eb5ee" />
        </pattern>
        <radialGradient id="fade">
          <stop stopColor="#fff" />
          <stop offset="1" stopColor="#fff" stopOpacity="0" />
        </radialGradient>
        <mask id="mask">
          <ellipse cx="160" cy="105" rx="166" ry="114" fill="url(#fade)" />
        </mask>
        <g id="board" strokeLinejoin="round">
          <path
            d="M74 90v12q0 4 5 7l73 40q8 4 16 0l73-40q5-3 5-7V90"
            fill="url(#edge)"
            stroke="#3f60d6"
          />
          <path
            d="M79 85l73-40q8-4 16 0l73 40q10 5 0 10l-73 40q-8 4-16 0L79 95q-10-5 0-10Z"
            fill="url(#top)"
            stroke="#7998ff"
          />
          {Array.from({ length: 8 }, (_, i) => (
            <path
              key={i}
              d={`M${92 + i * 6} ${106 + i * 3.3}v5`}
              stroke="#3451c0"
              strokeWidth="2"
            />
          ))}
          <path
            d="m183 131 15-8"
            stroke="white"
            strokeWidth="3"
            strokeLinecap="round"
          />
          <path
            d="m208 117 4-2"
            stroke={active ? "#53ffe2" : "#a3c4ff"}
            strokeWidth="3"
            strokeLinecap="round"
          />
        </g>
      </defs>
      <path mask="url(#mask)" d="M0 0h320v200H0z" fill="url(#dots)" />
      <g fill="none" stroke="#9eb6ff" strokeWidth="1.3">
        {[0, 1].map((i) => (
          <g key={i} transform={i ? "translate(320 0) scale(-1 1)" : ""}>
            <path d="M120 133 60 166H32m78-39-47 26H48m56-34-50 11-25-13m96-37L62 45v-9L36 22m64 57L60 57H39" />
            {[
              [32, 166],
              [48, 153],
              [29, 117],
              [36, 22],
              [39, 57],
            ].map(([x, y]) => (
              <circle key={x} cx={x} cy={y} r="3" fill="white" />
            ))}
          </g>
        ))}
      </g>
      <path d="m70 140 90 50 90-50-90-50z" fill="#6889ef" opacity=".14" />
      <use href="#board" y="30" />
      <use href="#board" y="10" />
      <use href="#board" y="-10" />
      <g className={active ? "pulsing" : ""}>
        <path d="M102 70v10l58 32 58-32V70" fill="#203fb5" />
        <path
          d="m102 70 58 32 58-32-58-32z"
          fill="url(#core)"
          stroke="#244cd4"
        />
        <g fill="white" transform="translate(160 70) matrix(1 .55 -1 .55 0 0)">
          {[0, 1, 2, 3, 4, 5, 6, 7, 8].map((i) => (
            <rect
              key={i}
              x={(i % 3) * 14 - 19}
              y={Math.floor(i / 3) * 14 - 19}
              width="10"
              height="10"
              rx="2"
              opacity={i === 4 ? 0.4 : 1}
            />
          ))}
        </g>
      </g>
    </svg>
  );
}
