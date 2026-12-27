// The booking form. It shows how many seats are left, and turns the button
// off once the order no longer fits.
export async function book(count: number, form: HTMLFormElement) {
  const button = form.querySelector('button')!
  const left = form.querySelector('.left')!
  button.disabled = true
  const answer = await fetch('/book', {
    method: 'POST',
    body: JSON.stringify({ count }),
  })
  const body = await answer.json()
  left.textContent = `${body.left} left`
  button.disabled = body.left < count
}
