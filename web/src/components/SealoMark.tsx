import React from 'react';

interface SealoMarkProps {
  className?: string;
}

export const SealoMark: React.FC<SealoMarkProps> = ({ className = 'w-8 h-8' }) => {
  return (
    <svg
      viewBox="0 0 32 32"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      className={className}
      aria-hidden="true"
    >
      <defs>
        <linearGradient id="sealo-brand-grad" x1="0" y1="0" x2="32" y2="32" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#3B82F6" />
          <stop offset="100%" stopColor="#1D4ED8" />
        </linearGradient>
      </defs>
      <rect width="32" height="32" rx="8" fill="url(#sealo-brand-grad)" />
      <rect
        x="0.75"
        y="0.75"
        width="30.5"
        height="30.5"
        rx="7.25"
        stroke="white"
        strokeOpacity="0.24"
        strokeWidth="1.5"
      />
      <path
        d="M16 7.2L22.6 10.1V15.7C22.6 20 19.8 23.8 16 24.9C12.2 23.8 9.4 20 9.4 15.7V10.1L16 7.2Z"
        fill="white"
        fillOpacity="0.14"
        stroke="white"
        strokeWidth="1.75"
        strokeLinejoin="round"
      />
      <path
        d="M13.2 16.1L15.1 18L19.1 14"
        stroke="white"
        strokeWidth="1.85"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
};
