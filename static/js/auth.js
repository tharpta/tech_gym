async function handleLogin(event) {
    event.preventDefault();
    const email = document.getElementById('email').value;
    const password = document.getElementById('password').value;
    
    // Clear previous error
    const errorDiv = document.getElementById('error');
    errorDiv.style.display = 'none';
    
    console.log('Attempting login with email:', email);
    
    try {
        const response = await fetch('/login', {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
            },
            body: JSON.stringify({
                email: email,
                password: password
            })
        });
        
        console.log('Response status:', response.status);
        const data = await response.json();
        console.log('Response data:', data);
        
        if (data.token) {
            console.log('Got token, storing in localStorage');
            localStorage.setItem('jwt_token', data.token);
            window.location.href = '/protected';
        } else {
            console.log('No token in response');
            errorDiv.textContent = data.error || 'Login failed';
            errorDiv.style.display = 'block';
        }
    } catch (error) {
        console.error('Login error:', error);
        errorDiv.textContent = 'An error occurred during login';
        errorDiv.style.display = 'block';
    }
}

function checkAuth() {
    const token = localStorage.getItem('jwt_token');
    if (!token) {
        window.location.href = '/login';
    }
}

function handleLogout() {
    localStorage.removeItem('jwt_token');
    window.location.href = '/login';
}
