declare module 'virtual:startup-two' {
  const plugin: import('@hieunyit/webkit-core').WebkitModule;
  export default plugin;
}

declare module 'virtual:startup-three' {
  export { default } from 'virtual:startup-two';
}

declare module 'virtual:startup-four' {
  export { default } from 'virtual:startup-two';
}

declare module 'virtual:startup-five' {
  export { default } from 'virtual:startup-two';
}

declare module 'virtual:startup-extra' {
  const payload: string;
  export default payload;
}
