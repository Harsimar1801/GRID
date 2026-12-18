// An illustrative topology. Coordinates are projected on a two-to-one isometric grid.
const tile =
  "M-76 -3 Q-81 0 -76 3 L-6 38 Q0 41 6 38 L76 3 Q81 0 76 -3 L6 -38 Q0 -41 -6 -38 Z";
function Tier({ y, top, main }: { y: number; top: boolean; main: boolean }) {
  return (
    <g transform={`translate(0 ${y})`}>
      <path
        d="M-79 0V18Q-79 20-76 22L-6 57Q0 60 6 57L76 22Q79 20 79 18V0"
        fill="url(#side)"
        stroke="#63717a"
        strokeWidth=".72"
      />
      <path
        d="M-77 17 0 55 77 17"
        fill="none"
        stroke="#020608"
        strokeWidth="2"
      />
      <path
        d={tile}
        fill={main ? "url(#jade)" : "url(#steel)"}
        stroke={main ? "#66e7bd" : "#9ca7ad"}
        strokeWidth=".95"
      />
      <path
        d={tile}
        transform="scale(.94)"
        fill="none"
        stroke={main ? "#43d49d" : "#b7c2c8"}
        opacity=".24"
      />
      <g transform="matrix(1 .5 0 1 -69 11)">
        {[0, 1, 2].map((i) => (
          <circle
            key={i}
            cx={i * 6}
            cy="0"
            r="1.55"
            fill={i === 2 ? "#849599" : "#71ffca"}
          />
        ))}
        <rect x="23" y="-2" width="36" height="4" rx="1.7" fill="#080e10" />
        <path
          d="M25 0h21"
          stroke={main ? "#30f8b0" : "#58656c"}
          strokeWidth="1.3"
        />
      </g>
      <g transform="matrix(1 -.5 0 1 11 42)">
        {Array.from({ length: 15 }, (_, i) => (
          <rect
            key={i}
            x={i * 3.8}
            width="1.7"
            height="8"
            rx=".7"
            fill="#05080a"
          />
        ))}
      </g>
      {top && (
        <g transform="matrix(1 .5 -1 .5 0 0)">
          <rect
            x="-31"
            y="-31"
            width="62"
            height="62"
            rx="5"
            fill={main ? "#0f513f" : "#39444c"}
            stroke={main ? "#70efc5" : "#73808a"}
            strokeWidth=".7"
          />
          {Array.from({ length: 9 }, (_, i) => (
            <rect
              key={i}
              x={(i % 3) * 16 - 22}
              y={Math.floor(i / 3) * 16 - 22}
              width="12.5"
              height="12.5"
              rx="1.25"
              fill={main ? "#91ffda" : "#9daab0"}
              opacity={main ? 1 : 0.8}
            />
          ))}
        </g>
      )}
    </g>
  );
}
function Stack({
  x,
  y,
  main = false,
}: {
  x: number;
  y: number;
  main?: boolean;
}) {
  return (
    <g transform={`translate(${x} ${y}) scale(${main ? 1.19 : 0.83})`}>
      <ellipse cy="14" rx="97" ry="40" fill="#020608" filter="url(#blur)" />
      <path
        d={tile}
        transform="scale(1.2)"
        fill="#111a1c"
        stroke={main ? "#369773" : "#485058"}
      />
      <path
        d={tile}
        transform="scale(1.07)"
        fill="#14362d"
        stroke="#52ecb8"
        strokeWidth="3"
        filter="url(#glow)"
      />
      <path d={tile} transform="scale(1.07)" fill="none" stroke="#54d4a6" />
      {(main ? [0, 1, 2, 3] : [0, 1]).map((i) => (
        <Tier key={i} y={-23 - i * 23} top={i === (main ? 3 : 1)} main={main} />
      ))}
    </g>
  );
}
const routes = [
  "M312 282 524 176",
  "M312 282 480 366 520 346 590 381",
  "M312 282 240 318 201 298.5 78 360",
];
export function Cluster() {
  return (
    <svg
      className="cluster"
      role="img"
      aria-label="Illustration of one GRID controller linked to three workers on a private network"
      viewBox="0 0 680 500"
      xmlns="http://www.w3.org/2000/svg"
    >
      <defs>
        <pattern
          id="lattice"
          width="64"
          height="32"
          patternUnits="userSpaceOnUse"
        >
          <path
            d="M0 0 64 32M64 0 0 32"
            stroke="#849da2"
            strokeWidth=".65"
            opacity=".32"
          />
          <circle cx="32" cy="16" r="1.1" fill="#7e9a96" opacity=".62" />
        </pattern>
        <radialGradient id="fade">
          <stop offset=".48" stopColor="white" />
          <stop offset="1" stopColor="white" stopOpacity="0" />
        </radialGradient>
        <mask id="haze">
          <ellipse cx="344" cy="265" rx="396" ry="266" fill="url(#fade)" />
        </mask>
        <linearGradient id="side">
          <stop stopColor="#192125" />
          <stop offset=".48" stopColor="#344148" />
          <stop offset=".51" stopColor="#1a2329" />
          <stop offset="1" stopColor="#0c1116" />
        </linearGradient>
        <linearGradient id="steel" x2=".3" y2="1">
          <stop stopColor="#53616b" />
          <stop offset="1" stopColor="#20282f" />
        </linearGradient>
        <linearGradient id="jade" x2=".3" y2="1">
          <stop stopColor="#279571" />
          <stop offset="1" stopColor="#103e35" />
        </linearGradient>
        <filter id="blur" x="-75%" width="250%" y="-100%" height="300%">
          <feGaussianBlur stdDeviation="13" />
        </filter>
        <filter id="glow" x="-75%" width="250%" y="-100%" height="300%">
          <feGaussianBlur stdDeviation="4" />
        </filter>
      </defs>
      <path fill="url(#lattice)" mask="url(#haze)" d="M0 0h680v500H0z" />
      <g fill="none" stroke="#71918b" opacity=".65">
        {[
          [96, 208],
          [192, 112],
          [384, 64],
          [608, 240],
          [320, 400],
          [448, 432],
          [192, 400],
          [64, 288],
        ].map(([x, y]) => (
          <path key={x + "-" + y} d={`M${x - 4} ${y}h8m-4 -4v8`} />
        ))}
      </g>
      {routes.map((d, i) => (
        <g key={d} fill="none" strokeLinejoin="round">
          <path
            d={d}
            stroke="#1ddca1"
            strokeWidth="7"
            opacity=".42"
            filter="url(#glow)"
          />
          <path d={d} stroke="#47e1ad" strokeWidth="1.65" />
          <path
            d={d}
            stroke="#c3ffef"
            strokeWidth="3.5"
            strokeLinecap="round"
            strokeDasharray="7 340"
            strokeDashoffset="-137"
            className="signal"
            style={{ animationDelay: -i * 1.2 + "s" }}
          />
        </g>
      ))}
      <Stack x={524} y={176} />
      <Stack x={312} y={282} main />
      <Stack x={121} y={339} />
      <Stack x={552} y={362} />
      <g fill="none" stroke="#819091" strokeWidth="1">
        <path d="M524 98V68M121 382v31M552 405v31" />
        <path stroke="#52dcac" d="M246 154 208 116H160" />
      </g>
      <g
        fontFamily="Consolas,monospace"
        textAnchor="middle"
        fontSize="14"
        fill="#c0ccce"
      >
        <text x="524" y="56">
          Worker 01
        </text>
        <text x="121" y="434">
          Worker 02
        </text>
        <text x="552" y="457">
          Worker 03
        </text>
        <text x="106" y="121" fill="#65e8b7">
          Controller
        </text>
      </g>
    </svg>
  );
}
