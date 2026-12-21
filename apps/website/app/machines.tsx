// Cabinet and device faces share a 1:0.46 projection. Keep the screens
// separate from their cases so the simulation can update them independently.
const blue = "#2457c5";
const ink = "#171717";
const paper = "#fff";
const side = "#deded9";
const shade = "#e6e5de";

export function Hardware() {
  return (
    <defs>
      <pattern id="vent" width="4" height="4" patternUnits="userSpaceOnUse">
        <path d="M1 0v4" stroke={ink} strokeWidth="1.35" />
      </pattern>
      <pattern id="keys" width="9" height="8" patternUnits="userSpaceOnUse">
        <rect
          x="1"
          y="1"
          width="6.5"
          height="5.5"
          fill={paper}
          strokeWidth="1"
        />
      </pattern>
      <g id="blade" strokeWidth="1.7">
        <path d="M-93 0v22L0 65l93-43V0" fill={side} />
        <path d="M0 43v22l93-43V0" fill={paper} />
        <path d="M-93 0 0-43 93 0 0 43Z" fill={paper} />
        <g transform="matrix(1 .46 0 1 -85 10)">
          <rect width="58" height="10" fill="url(#vent)" stroke="none" />
          <circle cx="70" cy="5" r="3" stroke="none" fill={blue} />
        </g>
        <g transform="matrix(1 -.46 0 1 10 46)">
          <path d="M0 0h37v6H0z" fill={ink} />
          <path d="M48 3h5m5 0h5m5 0h5" stroke={blue} strokeWidth="3" />
        </g>
      </g>
      <g id="controller">
        <path d="M-112 47 0-4l116 53L4 102Z" stroke="none" fill={shade} />
        <use href="#blade" y="28" />
        <use href="#blade" />
        <use href="#blade" y="-28" />
        <g
          transform="translate(0 -29) scale(1.75 1.4)"
          fill={blue}
          stroke="none"
        >
          <path d="M0-14 18-6 0 2-18-6ZM-18 0l5-2.3L0 3.5l13-5.8L18 0 0 8ZM-18 6l5-2.3L0 9.5l13-5.8L18 6 0 14Z" />
        </g>
      </g>
      <g id="notebook">
        <path fill={shade} stroke="none" d="M-105 27 29-34l86 42L-16 69Z" />
        <path fill={side} d="M-92 19l-13-80 5-3L18-118l6 1L38-36Z" />
        <path d="M-92 19l-8-83 124-53 9 80Z" fill={paper} />
        <path d="M-105-61l5-3m-4 3 12 80" fill="none" />
        <path d="M-92 19v6l73 36 128-59v-6Z" fill={side} />
        <path d="M-19 61v-6l128-59v6Z" fill={paper} />
        <path d="M-92 19 33-38 109-4-19 55Z" fill={paper} />
        <g transform="matrix(.92 -.42 1 .475 -76 18)">
          <path fill="url(#keys)" strokeWidth="1" d="M0 0h117v32H0z" />
          <path fill={side} strokeWidth="1" d="M35 26h47v5H35z" />
          <path fill="none" strokeWidth="1" d="M40 39h38v18H40z" />
        </g>
        <path d="M-79 28l7 3m5 2 6 3M26 36l31-14" strokeWidth="2" />
      </g>
      <g id="monitor">
        <path fill={shade} stroke="none" d="M-89 32 14-15 109 28 4 76Z" />
        <path d="M-42 34v5l30 14 58-27v-5" fill={side} />
        <path d="M-42 34 15 7 46 21-12 48Z" fill={paper} />
        <path d="M-18-2v32l8 4 30-14V-9Z" fill={side} />
        <path d="M-10 34V0" fill="none" />
        <path d="M-76-60l-8-4 144-66 8 4v99L-76 40l-8-4V-64" fill={side} />
        <path d="M-76-60 68-126v99L-76 40Z" fill={paper} />
        <path d="M-11 5l11-5" stroke={blue} strokeWidth="3" />
        <g transform="matrix(.88 -.4 .9 .42 -15 62)">
          <path fill={side} d="M0 0h113v40H0l-4-5V-5Z" />
          <path fill="url(#keys)" d="M-4-5h113v40H-4z" strokeWidth="1" />
          <path d="M26 28h48v6H26Z" fill={paper} strokeWidth="1" />
        </g>
      </g>
      <g id="tower">
        <path fill={shade} stroke="none" d="M-77 19 8-20l75 35L-4 56Z" />
        <path fill={paper} d="M-61-87 9-119 65-93 65 9-6 42-61 17Z" />
        <path fill={side} d="M-6-61 65-93 65 9-6 42Z" />
        <path d="M-61-87-6-61" fill="none" />
        <g transform="matrix(1 .46 0 1 -55 -75)">
          <path d="M0 0h43v8H0zM0 14h43v6H0z" fill={side} />
          <circle cx="35" cy="34" r="4" fill={blue} stroke="none" />
          <path d="M2 34h7m4 0h7" strokeWidth="3" />
          <path d="M0 55h43v33H0z" fill="url(#vent)" stroke="none" />
        </g>
        <g transform="matrix(1 -.46 0 1 3 -57)">
          <path d="M0 0h54v87H0z" strokeWidth="1" fill="none" />
          <path d="M7 8h21v17H7z" fill="url(#vent)" stroke="none" />
          <path d="M27 64h21v16H27z" fill="url(#vent)" stroke="none" />
        </g>
      </g>
    </defs>
  );
}

export function Computer({
  kind,
  progress,
  reverse,
}: {
  kind: string;
  progress: number;
  reverse: boolean;
}) {
  const laptop = kind === "notebook";
  return (
    <g transform={reverse ? "scale(-1 1)" : undefined}>
      <use href={"#" + kind} />
      {kind !== "tower" && (
        <g
          transform={
            laptop
              ? "matrix(.84 -.374 .10 .82 -93 -60)"
              : "matrix(1 -.46 0 1 -69 -55)"
          }
        >
          <rect
            width="130"
            height="80"
            fill={progress < 0 ? side : "#f4f7ff"}
          />
          {progress >= 0 && (
            <g transform={reverse ? "translate(130) scale(-1 1)" : undefined}>
              <path d="M0 13h130" strokeWidth="1" />
              <path
                strokeWidth="3"
                strokeLinecap="round"
                d="M7 7h.1m5 0h.1m5 0h.1"
              />
              <path
                stroke={blue}
                d="M12 24h43m-35 7h12m5 0h34M12 46h26"
                strokeWidth="3"
              />
              <path stroke={ink} d="M20 39h38m5 0h20" strokeWidth="2" />
              <path fill={paper} d="M12 57h106v11H12z" />
              <rect
                x="13"
                y="58"
                height="9"
                width={(104 * progress) / 100}
                fill={blue}
                stroke="none"
              />
            </g>
          )}
        </g>
      )}
    </g>
  );
}
