const form=document.getElementById("login-form");
const error=document.getElementById("error");
form.addEventListener("submit",async(event)=>{
  event.preventDefault(); error.hidden=true;
  const button=form.querySelector("button"); button.disabled=true;
  try{
    const response=await fetch("/api/login",{method:"POST",headers:{"Content-Type":"application/json"},credentials:"same-origin",body:JSON.stringify({username:form.username.value,password:form.password.value})});
    if(!response.ok) throw new Error(response.status===401?"Неверный логин или пароль":"Не удалось выполнить вход");
    const result=await response.json();
    sessionStorage.setItem("np-csrf-token",result.csrf_token);
    location.replace("/");
  }catch(e){error.textContent=e.message;error.hidden=false;}
  finally{button.disabled=false;}
});
