// The title of the browser tab: that of the page, after the number of unread notifications.

let name = document.title
let unread = 0

function write() {
  document.title = unread ? `(${unread}) ${name}` : name
}

export function nameTab(title: string): void {
  name = title
  write()
}

export function countInTab(count: number): void {
  unread = count
  write()
}
